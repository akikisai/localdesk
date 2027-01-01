package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func sha(s string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(s)))
}

// put は、画面からのアップロードと同じ口で送る。
func (p *pc) put(dir, name, body, over string) (string, bool) {
	p.t.Helper()
	code, out := p.do("PUT", "/api/upload?"+url.Values{"dir": {dir}, "name": {name}, "over": {over}, "mtime": {"1700000000000"}}.Encode(), strings.NewReader(body))
	if code != 200 {
		p.t.Fatalf("送れない %s/%s: %d %s", dir, name, code, out)
	}
	var r struct {
		Path string
		Same bool
	}
	json.Unmarshal(out, &r)
	return r.Path, r.Same
}

func (p *pc) state2() (files, trash map[string]string) {
	p.t.Helper()
	code, b := p.do("GET", "/api/state", nil)
	if code != 200 {
		p.t.Fatalf("状態 %d %s", code, b)
	}
	var s struct{ Files, Trash []struct{ Path, Hash string } }
	json.Unmarshal(b, &s)
	files, trash = map[string]string{}, map[string]string{}
	for _, f := range s.Files {
		files[f.Path] = f.Hash
	}
	for _, f := range s.Trash {
		trash[f.Path] = f.Hash
	}
	return
}

func (p *pc) exists(name string) bool {
	_, err := os.Lstat(filepath.Join(p.dir, name))
	return err == nil
}

// 同じ名前で送ったときは両方残り、同じ中身なら増えず、選んだときだけ置き換わる。
func TestUploadSameName(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "Mac-1"), startPC(t, "Mac-2")
	pair(t, a, b)
	a.put("", "表.txt", "1", "")
	if p, same := a.put("", "表.txt", "1", ""); p != "表.txt" || !same {
		t.Fatal("同じ中身で増えた", p, same)
	}
	if p, _ := a.put("", "表.txt", "2", ""); p != "表 (2).txt" {
		t.Fatal(p)
	}
	same(t, "両方残す", "表 (2).txt=2|表.txt=1", a, b)

	var r struct {
		Items []*Found
		Free  int64
	}
	json.Unmarshal(a.post("/api/clash", map[string]any{"Dir": "", "Names": []string{"表.txt", "無い.txt", "表 (2).TXT"}}, 200), &r)
	if r.Items[0] == nil || r.Items[0].Hash != sha("1") || r.Items[1] != nil || r.Items[2] == nil || r.Free <= 0 {
		t.Fatalf("重複の確認が違う %+v", r)
	}
	// 見せた中身と違っていたら、置き換えずに両方残す。
	if p, _ := a.put("", "表.txt", "3", sha("古い")); p != "表 (3).txt" {
		t.Fatal(p)
	}
	if p, _ := a.put("", "表.txt", "4", sha("1")); p != "表.txt" {
		t.Fatal(p)
	}
	same(t, "置き換え", "表 (2).txt=2|表 (3).txt=3|表.txt=4", a, b)
	// 置き換えた元は、どちらの PC のゴミ箱からも戻せる。
	eventually(t, "ゴミ箱", func() bool {
		_, x := a.state2()
		_, y := b.state2()
		return len(x) == 1 && len(y) == 1
	})
	_, tr := b.state2()
	for p, h := range tr {
		if h != sha("1") {
			t.Fatal("ゴミ箱の中身が違う", p)
		}
		b.post("/api/restore", map[string]any{"Paths": []string{p}}, 200)
	}
	eventually(t, "復元", func() bool { return strings.Count(a.files(), "=1") == 1 && a.files() == b.files() })
}

// 削除した名前で新しいものを作っても、古い方をゴミ箱から戻せる。
func TestTrashKeepsOld(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "Mac-1"), startPC(t, "Mac-2")
	pair(t, a, b)
	a.put("", "メモ.txt", "古い", "")
	same(t, "配る", "メモ.txt=古い", a, b)
	a.post("/api/delete", map[string]any{"Paths": []string{"メモ.txt"}}, 200)
	same(t, "消す", "", a, b)
	a.put("", "メモ.txt", "新しい", "")
	same(t, "作り直す", "メモ.txt=新しい", a, b)
	for i, op := range []func(){
		func() { b.write("メモ.txt", "外で作る") },
		func() { b.put("", "別.txt", "移す", ""); b.post("/api/move", mv("別.txt", "メモ.txt"), 200) },
		func() { b.post("/api/mkdir", map[string]string{"Path": "メモ.txt"}, 200) },
	} {
		b.post("/api/delete", map[string]any{"Paths": []string{"メモ.txt"}}, 200)
		eventually(t, "消える", func() bool { return !a.exists("メモ.txt") && !b.exists("メモ.txt") })
		op()
		eventually(t, "できる", func() bool { return a.exists("メモ.txt") && b.exists("メモ.txt") })
		eventually(t, fmt.Sprint("ゴミ箱に残る ", i), func() bool {
			_, x := a.state2()
			_, y := b.state2()
			return len(x) == i+2 && len(y) == i+2
		})
	}
}

func mv(from, to string) map[string]any {
	return map[string]any{"Items": []map[string]string{{"From": from, "To": to}}}
}

// 途中の 1 件が動かせなくても残りは動き、できた分とできなかった分が分かる。
func TestMovePartial(t *testing.T) {
	t.Parallel()
	a := startPC(t, "Mac-1")
	for _, n := range []string{"1.txt", "2.txt", "3.txt"} {
		a.put("", n, n, "")
	}
	a.put("箱", "2.txt", "元", "")
	eventually(t, "箱", func() bool { f, _ := a.state2(); _, ok := f["箱"]; return ok })
	items := func(on string) map[string]any {
		var l []map[string]string
		for _, n := range []string{"1.txt", "2.txt", "無い.txt", "3.txt"} {
			l = append(l, map[string]string{"From": n, "To": "箱/" + n, "On": on})
		}
		return map[string]any{"Items": l}
	}
	var r struct {
		Done   []struct{ From, To string }
		Failed []string
		Error  string
	}
	json.Unmarshal(a.post("/api/move", items(""), 200), &r)
	if len(r.Done) != 2 || !slices.Equal(r.Failed, []string{"2.txt", "無い.txt"}) || r.Error != errExists.Error() {
		t.Fatalf("%+v", r)
	}
	a.post("/api/move", map[string]any{"Items": []map[string]string{{"From": "2.txt", "To": "箱/2.txt", "On": "both"}}}, 200)
	if got := a.files(); got != "箱/1.txt=1.txt|箱/2 (2).txt=2.txt|箱/2.txt=元|箱/3.txt=3.txt" {
		t.Fatal(got)
	}
	a.post("/api/move", map[string]any{"Items": []map[string]string{{"From": "箱/3.txt", "To": "箱/2.txt", "On": "replace"}}}, 200)
	if got := a.files(); got != "箱/1.txt=1.txt|箱/2 (2).txt=2.txt|箱/2.txt=3.txt" {
		t.Fatal(got)
	}
	_, tr := a.state2()
	found := false
	for _, h := range tr {
		found = found || h == sha("元")
	}
	if !found {
		t.Fatal("置き換えた元がゴミ箱に無い", tr)
	}
	// 自分の中、自分自身、フォルダの置き換えは断る。
	a.post("/api/mkdir", map[string]string{"Path": "箱/中"}, 200)
	a.post("/api/move", mv("箱", "箱/中/箱"), 409)
	a.post("/api/mkdir", map[string]string{"Path": "中"}, 200)
	a.post("/api/move", map[string]any{"Items": []map[string]string{{"From": "中", "To": "箱/中", "On": "replace"}}}, 409)
	a.post("/api/move", map[string]any{"Items": []map[string]string{{"From": "中", "To": "箱/中", "On": "both"}}}, 200)
	if !a.exists("箱/中 2") {
		t.Fatal("フォルダの別名が違う")
	}
	// 大文字と小文字だけの変更はできる。
	a.put("", "abc.txt", "x", "")
	a.post("/api/move", mv("abc.txt", "ABC.txt"), 200)
	if f, _ := a.state2(); f["ABC.txt"] == "" {
		t.Fatal("大文字にできない", f)
	}
}

// 中身を元に戻したのと同時に、ほかの PC が途中の版を消しても、戻した中身は失われない。
func TestUndoWhileDeleted(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "Mac-1"), startPC(t, "Mac-2")
	pair(t, a, b)
	a.put("", "x.txt", "A", "")
	same(t, "A", "x.txt=A", a, b)
	a.put("", "x.txt", "B", sha("A"))
	same(t, "B", "x.txt=B", a, b)
	x, y := a.pullState(b.cfg.ID), b.pullState(a.cfg.ID)
	x.pulling.Lock()
	y.pulling.Lock()
	a.put("", "x.txt", "A", sha("B"))
	b.post("/api/delete", map[string]any{"Paths": []string{"x.txt"}}, 200)
	x.pulling.Unlock()
	y.pulling.Unlock()
	same(t, "戻した中身が残る", "x.txt=A", a, b)
}

// 隠しファイルだけが残ったフォルダも消え、一覧に戻ってこない。
func TestDeleteFolderWithHidden(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "Mac-1"), startPC(t, "Mac-2")
	pair(t, a, b)
	a.write("作業/中/本文.txt", "1")
	same(t, "配る", "作業/中/本文.txt=1", a, b)
	a.write("作業/.git/config", "x")
	b.write("作業/中/.DS_Store", "x")
	b.write("作業/中/~$本文.docx", "x")
	b.post("/api/delete", map[string]any{"Paths": []string{"作業"}}, 200)
	eventually(t, "消える", func() bool { return !a.exists("作業") && !b.exists("作業") })
	time.Sleep(400 * time.Millisecond)
	if f, _ := a.state2(); len(f) != 0 || a.exists("作業") || b.exists("作業") {
		t.Fatal("戻ってきた", f)
	}
	left := 0
	items, _ := os.ReadDir(filepath.Join(a.dir, trashDir))
	for _, i := range items {
		if strings.HasPrefix(i.Name(), leftPrefix) {
			left++
		}
	}
	if left == 0 {
		t.Fatal("隠しファイルの控えが無い")
	}
	// 新しく置いたばかりのファイルがあるフォルダは消さない。
	a.write("作業2/a.txt", "1")
	eventually(t, "配る", func() bool { return b.exists("作業2/a.txt") })
	st := a.getStore()
	st.scanMu.Lock()
	a.write("作業2/新.txt", "2")
	st.mu.Lock()
	st.removeDir("作業2")
	st.mu.Unlock()
	st.scanMu.Unlock()
	if !a.exists("作業2/新.txt") {
		t.Fatal("取り込む前のファイルが消えた")
	}
}

// 別々の PC で、同じ名前のファイルとフォルダを作っても、両方残ってそろう。
func TestFileAndFolderSameName(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "Mac-1"), startPC(t, "Mac-2")
	a.write("資料", "ファイル")
	b.write("資料/中.txt", "フォルダ")
	eventually(t, "取り込み", func() bool { x, _ := a.state2(); y, _ := b.state2(); return len(x) == 1 && len(y) == 2 })
	pair(t, a, b)
	same(t, "両方残る", "資料 (Mac-1)=ファイル|資料/中.txt=フォルダ", a, b)
	// 片方を消して、もう片方の種類で作り直したときは、新しい方に従う。
	a.post("/api/delete", map[string]any{"Paths": []string{"資料"}}, 200)
	a.put("", "資料", "差し替え", "")
	same(t, "作り直し", "資料 (Mac-1)=ファイル|資料=差し替え", a, b)
	a.post("/api/delete", map[string]any{"Paths": []string{"資料"}}, 200)
	a.put("資料", "中.txt", "また", "")
	same(t, "戻す", "資料 (Mac-1)=ファイル|資料/中.txt=また", a, b)
	// ファイルの下には作れない。
	code, out := a.do("PUT", "/api/upload?dir="+url.QueryEscape("資料 (Mac-1)")+"&name=x.txt", strings.NewReader("x"))
	if code != 409 || !strings.Contains(string(out), "資料 (Mac-1)") {
		t.Fatal(code, string(out))
	}
}

func TestFoldersAndHidden(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "Mac-1"), startPC(t, "Mac-2")
	pair(t, a, b)
	a.post("/api/folders", map[string]any{"Paths": []string{"空", "空/中", "空"}}, 200)
	eventually(t, "空のフォルダ", func() bool { return b.exists("空/中") })
	for _, n := range []string{".DS_Store", "~$表.xlsx", "Thumbs.db", "a.crdownload"} {
		if code, _ := a.do("PUT", "/api/upload?name="+url.QueryEscape(n), strings.NewReader("x")); code != 409 {
			t.Error("隠しファイルが入った", n)
		}
	}
	a.put("空", "a.txt", "1", "")
	var z struct{ URL string }
	json.Unmarshal(a.post("/api/zip", map[string]any{"Paths": []string{"空"}}, 200), &z)
	_, body := a.do("GET", z.URL, nil)
	r, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range r.File {
		names = append(names, f.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"空/", "空/a.txt", "空/中/"}) {
		t.Fatal(names)
	}
}

// 長い名前に番号や PC の名前を足しても、上限を超えない。
func TestLongNames(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "Mac-1"), startPC(t, "とても長い名前のついたパソコン")
	long := strings.Repeat("長", 260) + ".txt"
	pair(t, a, b)
	p1, _ := a.put("", long, "1", "")
	p2, _ := a.put("", long, "2", "")
	if len([]rune(p1)) > 200 || !strings.HasSuffix(p2, " (2).txt") || len([]rune(p2)) > 250 {
		t.Fatal(len([]rune(p1)), p2)
	}
	eventually(t, "届く", func() bool { return b.exists(p1) && b.exists(p2) })
	// 両方で同時に書き換えると、別名が付く。
	for _, x := range []*pc{a, b} {
		x.getStore().scanMu.Lock()
	}
	a.write(p1, "A の変更")
	b.write(p1, "B の変更です")
	for _, x := range []*pc{a, b} {
		x.getStore().scanMu.Unlock()
	}
	eventually(t, "そろう", func() bool {
		f := a.files()
		return f == b.files() && strings.Contains(f, "A の変更") && strings.Contains(f, "B の変更です")
	})
	// Mac で直に作った上限いっぱいの名前も、番号を付けられる。
	max := strings.Repeat("あ", 251) + ".txt"
	if got := numbered(max, 12); len([]rune(got)) > 250 || !strings.HasSuffix(got, " (12).txt") {
		t.Fatal(got)
	}
	if got := cleanName(strings.Repeat("😀", 200) + ".jpg"); !strings.HasSuffix(got, ".jpg") || len(got) > 1000 {
		t.Fatal(got)
	}
}

func TestCompose(t *testing.T) {
	for in, want := range map[string]string{
		"か\u3099": "が", "ハ\u309a": "パ", "e\u0301te\u0301": "été", "\u1112\u1161\u11ab\u1100\u1173\u11af": "한글",
		"a\u0302\u0301": "ấ", "u\u0308\u030c": "ǚ", "и\u0306": "й", "普通.txt": "普通.txt", "\u0301": "\u0301", "あ\u3099": "あ\u3099",
	} {
		if got := compose(in); got != want {
			t.Errorf("%q: %q want %q", in, got, want)
		}
		if got := compose(want); got != want {
			t.Errorf("2 回目で変わる %q", want)
		}
	}
}

func FuzzCleanName(f *testing.F) {
	for _, s := range []string{"a.txt", "..", "CON", "con.txt", " . ", "a/b", "\xff", "é", strings.Repeat("x", 300), "a. ", "\u202e", "名前 .txt"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n := cleanName(s)
		if n == "" || n != cleanName(n) || strings.ContainsAny(n, badChars) || strings.HasPrefix(n, ".") || strings.HasSuffix(n, ".") || strings.HasSuffix(n, " ") || reserved.MatchString(n) {
			t.Fatalf("%q → %q → %q", s, n, cleanName(n))
		}
		if !ignored(n) && !validPath(n) {
			t.Fatalf("使えない名前 %q → %q", s, n)
		}
		if m := numbered(n, 2); !ignored(m) && !validPath(m) {
			t.Fatalf("使えない番号付き %q", m)
		}
	})
}

// 記録や設定が壊れても起動でき、ファイルと登録が残る。
func TestBrokenRecords(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), filepath.Join(t.TempDir(), "LocalDesk")
	opt := Options{Home: home, Bind: "127.0.0.1", HTTPSPorts: []string{"0"}, HTTPPorts: []string{"0"}, LocalPort: "0", Quiet: true, Tick: 50 * time.Millisecond}
	start := func() *Node {
		n, err := newNode(opt)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	n := start()
	if err := n.setWorkspace(dir); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("1"), 0o644)
	n.getStore().Scan()
	n.getStore().Scan()
	n.getStore().Flush()
	n.cfg.Peers["x"] = &Peer{ID: "x", Name: "相手"}
	n.save()
	id, group := n.cfg.ID, n.cfg.Group.ID
	n.Stop()
	start().Stop() // ここで控えができる
	for _, bad := range []string{"", "{\"id\":", "\x00\x00\x00"} {
		os.WriteFile(filepath.Join(home, "config.json"), []byte(bad), 0o600)
		os.WriteFile(filepath.Join(dir, indexFile), []byte(bad), 0o600)
		n := start()
		if n.cfg.ID != id || n.cfg.Group.ID != group || n.cfg.Peers["x"] == nil || n.cfg.Workspace != dir {
			t.Fatalf("控えに戻らない %q %+v", bad, n.cfg)
		}
		n.getStore().Scan()
		n.getStore().Scan()
		if e, ok := n.getStore().Get("a.txt"); !ok || e.Deleted || e.Hash != sha("1") {
			t.Fatal("記録が作り直されない", bad)
		}
		n.Stop()
	}
	os.WriteFile(filepath.Join(home, "config.json"), nil, 0o600)
	os.WriteFile(filepath.Join(home, "config.json.bak"), []byte("?"), 0o600)
	if n := start(); n.cfg.ID == "" || n.cfg.Group.ID == "" {
		t.Fatal("新しい設定で始まらない")
	}
}

// 知らせが届かないときの、アドレスを尋ねる探し方。
func TestLook(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "Mac-1"), startPC(t, "Mac-2")
	look := func() { b.look(context.Background(), b.pairClient(), "127.0.0.1", a.httpsPort) }
	look()
	_, s := b.do("GET", "/api/state", nil)
	if !strings.Contains(string(s), `"found":[{`) || !strings.Contains(string(s), "Mac-1") {
		t.Fatal(string(s))
	}
	b.look(context.Background(), b.pairClient(), "127.0.0.1", b.httpsPort)
	if len(b.found) != 1 {
		t.Fatal("自分を見つけた")
	}
	pair(t, a, b)
	// 登録済みの相手のアドレスが変わっていたら、尋ねて見つけたものに直す。
	b.mu.Lock()
	b.cfg.Peers[a.cfg.ID].Addr = "127.0.0.1:1"
	b.mu.Unlock()
	look()
	b.mu.Lock()
	addr := b.cfg.Peers[a.cfg.ID].Addr
	b.mu.Unlock()
	if addr != "127.0.0.1:"+a.httpsPort {
		t.Fatal(addr)
	}
	_, n, _ := net.ParseCIDR("10.1.2.0/25")
	if l := around(lanAddr{ip: net.IPv4(10, 1, 2, 3).To4(), net: n}); len(l) != 125 || l[0] != "10.1.2.1" || slices.Contains(l, "10.1.2.3") || slices.Contains(l, "10.1.2.127") {
		t.Fatal(len(l), l)
	}
}

// 言語は端末ごとに残り、ほかの端末には影響しない。
func TestLanguage(t *testing.T) {
	t.Parallel()
	a := startPC(t, "Mac-1")
	lang := func(f func(string, string, io.Reader) (int, []byte)) string {
		_, b := f("GET", "/api/state", nil)
		var s struct{ Lang string }
		json.Unmarshal(b, &s)
		return s.Lang
	}
	a.post("/api/lang", map[string]string{"Lang": "zh"}, 200)
	a.post("/api/lang", map[string]string{"Lang": "xx"}, 409)
	if lang(a.do) != "zh" {
		t.Fatal(lang(a.do))
	}
	a.mu.Lock()
	a.cfg.Clients["c1"] = &Client{ID: "c1", Name: "iPhone", Kind: "iphone"}
	a.cfg.Clients["c2"] = &Client{ID: "c2", Name: "iPhone", Kind: "iphone", Main: "c1"}
	a.mu.Unlock()
	phone := session{who: Origin{ID: "c2"}}
	if err := a.setLang(phone, "en"); err != nil {
		t.Fatal(err)
	}
	if st := a.state(phone); st["lang"] != "en" || a.state(session{who: Origin{ID: "c1"}})["lang"] != "en" || lang(a.do) != "zh" {
		t.Fatal(st["lang"])
	}
	b, _ := os.ReadFile(filepath.Join(a.opt.Home, "config.json"))
	if !strings.Contains(string(b), `"lang": "zh"`) || !strings.Contains(string(b), `"lang": "en"`) {
		t.Fatal("保存されていない")
	}
	r, _ := http.NewRequest("POST", "/", nil)
	r.Header.Set("X-Lang", "en")
	if word(r, "copy") != " copy" || word(nil, "copy") != " のコピー" {
		t.Fatal("言葉が違う")
	}
}

// 取り込めないものは、間を空けて試し直す。
func TestRetryBackoff(t *testing.T) {
	t.Parallel()
	a := startPC(t, "Mac-1")
	if !a.canRetry("h") {
		t.Fatal()
	}
	for range 40 {
		a.failed("h")
	}
	if a.canRetry("h") || time.Until(a.retry["h"].until) > 5*time.Minute {
		t.Fatal(a.retry["h"])
	}
	if !a.tooBig(a.getStore(), Entry{Size: 1 << 60}) || a.tooBig(a.getStore(), Entry{Size: 10}) {
		t.Fatal("空き容量の判断が違う")
	}
}

func TestPasteClash(t *testing.T) {
	t.Parallel()
	a := startPC(t, "Mac-1")
	out := t.TempDir()
	w := func(n, body string) string {
		f := filepath.Join(out, n)
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte(body), 0o644)
		return f
	}
	a.put("", "x.txt", "元", "")
	a.put("資料", "1.txt", "元", "")
	a.put("資料", "2.txt", "同じ", "")
	eventually(t, "資料", func() bool { f, _ := a.state2(); _, ok := f["資料"]; return ok })
	x := w("x.txt", "新")
	w("資料/1.txt", "新")
	w("資料/2.txt", "同じ")
	w("資料/.DS_Store", "x")
	os.MkdirAll(filepath.Join(out, "資料/空"), 0o755)
	srcs := []string{x, filepath.Join(out, "資料"), w(".隠し", "x")}
	st := a.getStore()
	if c := st.importClash("", srcs); len(c) != 2 || !c["資料"].Old.Dir || c["x.txt"].New.Dir {
		t.Fatalf("%+v", c)
	}
	if _, err := st.Import("", srcs, Origin{}, map[string]string{"x.txt": "replace", "資料": "merge"}, " のコピー"); err != nil {
		t.Fatal(err)
	}
	if got := a.files(); got != "x.txt=新|資料/1 (2).txt=新|資料/1.txt=元|資料/2.txt=同じ" || !a.exists("資料/空") {
		t.Fatal(got)
	}
	if got, err := st.Import("", srcs, Origin{}, map[string]string{"x.txt": "skip", "資料": "skip"}, ""); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func TestPlainErrors(t *testing.T) {
	a := t.TempDir()
	os.WriteFile(filepath.Join(a, "f"), nil, 0o644)
	_, err := os.Open(filepath.Join(a, "f", "x"))
	_, long := os.Create(filepath.Join(a, strings.Repeat("x", 2000)))
	for _, e := range []error{err, long} {
		if got := plain(e).Error(); e == nil || strings.ContainsAny(got, "/") || got == e.Error() {
			t.Errorf("%v → %v", e, got)
		}
	}
	if plain(errExists) != errExists {
		t.Error("自前の文まで変えた")
	}
}

// 3 台で無作為に操作しても、最後に中身がそろい、消していない中身が失われない。
func TestRandomOps(t *testing.T) {
	seeds := 6
	if testing.Short() {
		seeds = 2
	}
	from := 0
	// 種を増やして調べるとき用。例: LOCALDESK_SEEDS=100,124
	fmt.Sscanf(os.Getenv("LOCALDESK_SEEDS"), "%d,%d", &from, &seeds)
	for seed := from; seed < seeds; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			randomOps(t, uint64(seed)+1, seed%2 == 1)
		})
	}
}

func randomOps(t *testing.T, seed uint64, disk bool) {
	r := rand.New(rand.NewPCG(seed, 7))
	ps := []*pc{startPC(t, "Mac-1"), startPC(t, "Mac-2"), startPC(t, "Mac-3")}
	pair(t, ps[0], ps[1])
	pair(t, ps[0], ps[2])
	names := []string{"a.txt", "A.TXT", "が.txt", "か\u3099.txt", "x", "x/b.txt", "x/a.txt", "x/y/c.txt", "y", "y/a.txt", "a (2).txt"}
	var sent []string
	var log []string
	pick := func() string { return names[r.IntN(len(names))] }
	some := func(p *pc, tr bool) string {
		f, d := p.state2()
		if tr {
			f = d
		}
		var l []string
		for k := range f {
			l = append(l, k)
		}
		slices.Sort(l)
		if len(l) == 0 {
			return pick()
		}
		return l[r.IntN(len(l))]
	}
	send := func(p *pc, path string, in any) {
		b, _ := json.Marshal(in)
		p.do("POST", path, bytes.NewReader(b))
	}
	for i := range 70 {
		k := r.IntN(3)
		p := ps[k]
		body := fmt.Sprintf("中身 %d-%d", seed, i)
		n := pick()
		op := r.IntN(10)
		log = append(log, fmt.Sprintf("%d: PC%d op%d %s", i, k+1, op, n))
		switch {
		case op < 3:
			over := ""
			if f, _ := p.state2(); r.IntN(2) == 0 {
				over = f[n]
			}
			d := path.Dir(n)
			if d == "." {
				d = ""
			}
			if code, _ := p.do("PUT", "/api/upload?"+url.Values{"dir": {d}, "name": {path.Base(n)}, "over": {over}}.Encode(), strings.NewReader(body)); code == 200 {
				sent = append(sent, body)
			}
		case op == 3:
			send(p, "/api/mkdir", map[string]string{"Path": n})
		case op < 6:
			send(p, "/api/move", map[string]any{"Items": []map[string]string{{"From": some(p, false), "To": n, "On": []string{"both", "replace", ""}[r.IntN(3)]}}})
		case op == 6:
			send(p, "/api/delete", map[string]any{"Paths": []string{some(p, false)}})
		case op == 7:
			send(p, "/api/restore", map[string]any{"Paths": []string{some(p, true)}})
		case !disk && op >= 8:
			// しばらく受け取れなくして、その間に別々の変更が重なるようにする。
			for _, o := range ps {
				if o != p {
					if ps := p.pullState(o.cfg.ID); ps.pulling.TryLock() {
						time.AfterFunc(time.Duration(200+r.IntN(900))*time.Millisecond, ps.pulling.Unlock)
					}
				}
			}
		case disk && op == 8:
			f := filepath.Join(p.dir, n)
			os.MkdirAll(filepath.Dir(f), 0o755)
			os.WriteFile(f, []byte(body), 0o644)
		case disk && op == 9:
			os.Rename(filepath.Join(p.dir, some(p, false)), filepath.Join(p.dir, n))
		}
		time.Sleep(time.Duration(r.IntN(60)) * time.Millisecond)
	}
	all := func(p *pc) (string, string) {
		f, d := p.state2()
		x, _ := json.Marshal(f)
		y, _ := json.Marshal(d)
		return string(x), string(y)
	}
	okSince := time.Time{}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		f0, d0 := all(ps[0])
		good := true
		for _, p := range ps[1:] {
			f, d := all(p)
			good = good && f == f0 && d == d0 && p.files() == ps[0].files()
		}
		for _, p := range ps {
			good = good && len(p.getStore().Wanted(true)) == 0
		}
		if !good {
			okSince = time.Time{}
		} else if okSince.IsZero() {
			okSince = time.Now()
		} else if time.Since(okSince) > 500*time.Millisecond {
			break
		}
		if time.Now().After(end) {
			for _, p := range ps {
				f, d := all(p)
				t.Logf("%s\n 一覧 %s\n ゴミ箱 %s\n 実物 %s", p.cfg.Name, f, d, p.files())
			}
			t.Fatalf("そろわない\n%s", strings.Join(log, "\n"))
		}
	}
	// 一覧と実物が合っている。
	f, d := ps[0].state2()
	have := map[string]bool{}
	for p, h := range f {
		have[h] = true
		if h != "" && sha(ps[0].read(p)) != h {
			t.Errorf("一覧と実物が違う %s", p)
		}
	}
	for _, h := range d {
		have[h] = true
	}
	if !disk {
		for _, b := range sent {
			if !have[sha(b)] {
				t.Errorf("失われた %q\n%s", b, strings.Join(log, "\n"))
			}
		}
	}
}

func TestWindowsNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip()
	}
	t.Parallel()
	a := startPC(t, "Mac-1")
	a.mu.Lock()
	a.cfg.Peers["w"] = &Peer{ID: "w", Name: "Win", Kind: "windows"}
	a.mu.Unlock()
	a.write("a:b?.txt", "1")
	eventually(t, "直し方が出る", func() bool {
		_, b := a.do("GET", "/api/state", nil)
		return strings.Contains(string(b), `"fix":"a_b_.txt"`)
	})
	a.post("/api/move", mv("a:b?.txt", "a_b_.txt"), 200)
	if _, b := a.do("GET", "/api/state", nil); strings.Contains(string(b), `"fix"`) {
		t.Fatal(string(b))
	}
}
