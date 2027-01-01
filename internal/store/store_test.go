package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 新しく置いたばかりで、まだ取り込んでいないファイルがあるフォルダは消さない。
func TestRemoveDirKeepsNewFiles(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, func() Origin { return Origin{ID: "a", Name: "Mac"} }, func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Add("作業", "a.txt", NowMs(), 1, Origin{ID: "a"}, strings.NewReader("1")); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(dir, "作業", "新.txt")
	os.WriteFile(fresh, []byte("2"), 0o644)
	resume := s.Pause()
	s.mu.Lock()
	s.removeDir("作業")
	s.mu.Unlock()
	resume()
	if b, _ := os.ReadFile(fresh); string(b) != "2" {
		t.Fatal("取り込む前のファイルが消えた")
	}
}

func openAs(t *testing.T, id string) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(dir, func() Origin { return Origin{ID: id, Name: id} }, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, dir
}

// ほかの PC の変更を反映する瞬間に、別のアプリが同じファイルを保存しても、その中身を失わない。
func TestSaveDuringApplyIsKept(t *testing.T) {
	const mine = "保存したばかりの中身"
	for name, apply := range map[string]func(a, b *Store){
		"削除": func(a, b *Store) { a.Delete([]string{"x.txt"}, a.self()) },
		"上書き": func(a, b *Store) {
			e, _ := a.Get("x.txt")
			a.Write("x.txt", e.Hash, []byte("相手の編集"), a.self())
		},
		"別々の編集": func(a, b *Store) {
			e, _ := a.Get("x.txt")
			b.Write("x.txt", e.Hash, []byte("b の編集"), b.self())
			a.Write("x.txt", e.Hash, []byte("a の編集 1"), a.self())
			e, _ = a.Get("x.txt")
			a.Write("x.txt", e.Hash, []byte("a の編集 2"), a.self())
		},
		"画面での保存": func(a, b *Store) {
			e, _ := b.Get("x.txt")
			b.Write("x.txt", e.Hash, []byte("画面の編集"), b.self())
		},
		"画面での削除": func(a, b *Store) { b.Delete([]string{"x.txt"}, b.self()) },
	} {
		t.Run(name, func(t *testing.T) {
			a, _ := openAs(t, "a")
			b, dir := openAs(t, "b")
			if _, err := a.Add("", "x.txt", NowMs(), -1, a.self(), strings.NewReader("元")); err != nil {
				t.Fatal(err)
			}
			pull := func() {
				list, _ := a.Since(0)
				b.Merge(list)
				for _, e := range b.Wanted(true) {
					if f, err := a.Open(e.Hash); err == nil {
						b.Place(e, f)
						f.Close()
					}
				}
			}
			pull()
			hit := false
			b.onMove = func(p string) {
				if !hit && p == "x.txt" {
					hit = true
					os.WriteFile(filepath.Join(dir, p), []byte(mine), 0o644)
				}
			}
			apply(a, b)
			for range 4 {
				pull()
				b.Scan()
			}
			if !hit {
				t.Fatal("割り込めていない")
			}
			found := false
			for _, e := range b.Snapshot() {
				if e.Deleted || e.Dir {
					continue
				}
				body, _ := os.ReadFile(filepath.Join(dir, e.Path))
				if h, _ := b.hashFile(e.Path); h != e.Hash {
					t.Errorf("%s の記録と中身が違う: %q", e.Path, body)
				}
				found = found || string(body) == mine
			}
			if !found {
				t.Error("保存した中身が消えた")
			}
			// ゴミ箱の中身は、名前のハッシュと一致する。違うと復元できない。
			items, _ := os.ReadDir(filepath.Join(dir, TrashDir))
			for _, it := range items {
				if h, _ := b.hashFile(TrashDir + "/" + it.Name()); h != it.Name() {
					t.Errorf("ゴミ箱の中身が名前と違う: %s", it.Name())
				}
			}
		})
	}
}

// 名前だけが届いたファイルと同じ名前のフォルダができても、ファイルの中身を失わない。
func TestFolderOverPendingFile(t *testing.T) {
	t.Parallel()
	a, da := openAs(t, "A")
	b, db := openAs(t, "B")
	if _, err := a.Add("", "x", 0, 1, Origin{ID: "A", Name: "A"}, strings.NewReader("1")); err != nil {
		t.Fatal(err)
	}
	b.Merge(a.Snapshot())
	if err := os.MkdirAll(filepath.Join(db, "x", "y"), 0o755); err != nil {
		t.Fatal(err)
	}
	b.Scan()
	b.Scan()
	if !a.Merge(b.Snapshot()) {
		t.Fatal("取り込めない")
	}
	if e, _ := a.Get("x"); !e.Dir || e.Deleted {
		t.Fatalf("フォルダが残っていない: %+v", e)
	}
	if got, err := os.ReadFile(filepath.Join(da, "x (A)")); err != nil || string(got) != "1" {
		t.Fatal("ファイルが別名で残っていない", string(got), err)
	}
}
