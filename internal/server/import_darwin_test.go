package server

import (
	"path/filepath"
	"strings"
	"testing"

	"localdesk/internal/store"
)

// クリップボードを通ると濁点の持ち方が変わる。それでも、自分の中への貼り付けと、同じ場所への貼り付けを見分ける。
func TestImportDecomposed(t *testing.T) {
	t.Parallel()
	a := startPC(t, "A")
	a.write("フォルダ/中/メモ.txt", "1")
	same(t, "はじめ", "フォルダ/中/メモ.txt=1", a)
	st := a.getStore()
	src := filepath.Join(a.dir, strings.ReplaceAll("フォルダ", "ダ", "タ\u3099"))
	if _, err := st.Import("フォルダ/中", []string{src}, store.Origin{}, nil, " のコピー"); err == nil {
		t.Fatal("自分の中へコピーできてしまった")
	}
	if got, err := st.Import("", []string{src}, store.Origin{}, nil, " のコピー"); err != nil || got[0] != "フォルダ のコピー" {
		t.Fatal(got, err)
	}
}
