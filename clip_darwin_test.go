package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// 利用者のクリップボードを書き換えないよう、別名のクリップボードで確かめる。
func TestClipboard(t *testing.T) {
	t.Setenv("LOCALDESK_CLIP", "localdesk-test-"+randID(6))
	dir := t.TempDir()
	want := []string{filepath.Join(dir, "日本語 と'記号\".txt"), filepath.Join(dir, "フォルダ")}
	os.WriteFile(want[0], []byte("1"), 0o644)
	os.Mkdir(want[1], 0o755)
	if err := setClipFiles(want); err != nil {
		t.Fatal(err)
	}
	img := filepath.Join(dir, "画像.png")
	got, err := clipFiles(img)
	for i := range got {
		got[i] = compose(got[i])
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %q want %q %v", got, want, err)
	}
	put := clipJS + `function run(a) { pb.clearContents; pb.setDataForType($.NSImage.alloc.initWithContentsOfFile(a[0]).TIFFRepresentation, 'public.tiff'); }`
	if out, err := exec.Command("osascript", "-l", "JavaScript", "-e", put, "icon1024.png").CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
	if got, err := clipFiles(img); err != nil || !slices.Equal(got, []string{img}) {
		t.Fatal(got, err)
	}
	if fi, err := os.Stat(img); err != nil || fi.Size() < 1000 {
		t.Fatal("画像を書き出せていない", err)
	}
}

// クリップボードを通ると濁点の持ち方が変わる。それでも、自分の中への貼り付けと、同じ場所への貼り付けを見分ける。
func TestImportDecomposed(t *testing.T) {
	t.Parallel()
	a := startPC(t, "A")
	a.write("フォルダ/中/メモ.txt", "1")
	same(t, "はじめ", "フォルダ/中/メモ.txt=1", a)
	st := a.getStore()
	src := filepath.Join(a.dir, strings.ReplaceAll("フォルダ", "ダ", "タ\u3099"))
	if _, err := st.Import("フォルダ/中", []string{src}, Origin{}, nil, " のコピー"); err == nil {
		t.Fatal("自分の中へコピーできてしまった")
	}
	if got, err := st.Import("", []string{src}, Origin{}, nil, " のコピー"); err != nil || got[0] != "フォルダ のコピー" {
		t.Fatal(got, err)
	}
}
