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
