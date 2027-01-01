package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreview(t *testing.T) {
	t.Parallel()
	a := startPC(t, "A")
	src := t.TempDir()
	txt := filepath.Join(src, "a.txt")
	os.WriteFile(txt, []byte("\ufeff"+strings.Repeat("見積書の本文です。\n", 400)), 0o644)
	pdf, docx := filepath.Join(a.dir, "資料.pdf"), filepath.Join(a.dir, "書類.docx")
	out, err := exec.Command("cupsfilter", "-i", "text/plain", "-m", "application/pdf", txt).Output()
	if err != nil {
		t.Skip("PDF を作れない環境")
	}
	os.WriteFile(pdf, out, 0o644)
	if b, err := exec.Command("textutil", "-convert", "docx", "-inputencoding", "UTF-8", txt, "-output", docx).CombinedOutput(); err != nil {
		t.Fatal(string(b))
	}
	a.write("壊れた.pdf", "これは PDF ではない")
	eventually(t, "取り込み", func() bool {
		n := 0
		for _, p := range []string{"資料.pdf", "書類.docx", "壊れた.pdf"} {
			if e, ok := a.getStore().Get(p); ok && e.Have() {
				n++
			}
		}
		return n == 3
	})
	get := func(p, ext, more string) (int, []byte) {
		e, _ := a.getStore().Get(p)
		return a.do("GET", "/api/preview?hash="+e.Hash+"&ext="+ext+more, nil)
	}
	code, b := get("資料.pdf", ".pdf", "&what=meta")
	var m Pages
	if json.Unmarshal(b, &m); code != 200 || len(m.Pages) < 5 || m.Pages[0][0] < 100 {
		t.Fatalf("%d %s", code, b)
	}
	if code, b = get("資料.pdf", ".pdf", "&what=page&i=4&w=1400"); code != 200 || len(b) < 5000 || b[0] != 0xff {
		t.Fatal("5 ページ目", code, len(b))
	}
	if code, _ = get("資料.pdf", ".pdf", "&what=page&i=999&w=1400"); code != 404 {
		t.Fatal("無いページ", code)
	}
	if code, b = get("書類.docx", ".docx", "&what=meta"); code != 200 || !strings.Contains(string(b), `"html":true`) {
		t.Fatalf("%d %s", code, b)
	}
	if code, b = get("書類.docx", ".docx", "&what=html"); code != 200 || !strings.Contains(string(b), "見積書の本文") {
		t.Fatal("docx", code, len(b))
	}
	if code, _ = get("壊れた.pdf", ".pdf", "&what=meta"); code != 404 {
		t.Fatal("壊れた PDF", code)
	}
}
