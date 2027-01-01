package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"localdesk/internal/ids"
	"localdesk/internal/names"
)

// 利用者のクリップボードを書き換えないよう、別名のクリップボードで確かめる。
func TestClipboard(t *testing.T) {
	t.Setenv("LOCALDESK_CLIP", "localdesk-test-"+ids.New(6))
	dir := t.TempDir()
	want := []string{filepath.Join(dir, "日本語 と'記号\".txt"), filepath.Join(dir, "フォルダ")}
	os.WriteFile(want[0], []byte("1"), 0o644)
	os.Mkdir(want[1], 0o755)
	if err := SetClipFiles(want); err != nil {
		t.Fatal(err)
	}
	img := filepath.Join(dir, "画像.png")
	got, err := ClipFiles(img)
	for i := range got {
		got[i] = names.Compose(got[i])
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %q want %q %v", got, want, err)
	}
	put := clipJS + `function run(a) { pb.clearContents; pb.setDataForType($.NSImage.alloc.initWithContentsOfFile(a[0]).TIFFRepresentation, 'public.tiff'); }`
	if out, err := exec.Command("osascript", "-l", "JavaScript", "-e", put, "../../web/icon.png").CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
	if got, err := ClipFiles(img); err != nil || !slices.Equal(got, []string{img}) {
		t.Fatal(got, err)
	}
	if fi, err := os.Stat(img); err != nil || fi.Size() < 1000 {
		t.Fatal("画像を書き出せていない", err)
	}
}
