package platform

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

// 本物の WebView2 で窓を開き、ページが動くことと、頼めば閉じることを確かめる。
func TestWebWindow(t *testing.T) {
	if _, err := webViewDLL(); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	t.Setenv("LocalAppData", dir)
	Icon, _ = os.ReadFile("../../web/icon.png")
	got := make(chan string, 1)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			b, _ := io.ReadAll(r.Body)
			got <- string(b)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<script>fetch('/', {method: 'POST', body: innerWidth > 300 && !document.hidden ? 'ok' : 'size ' + innerWidth})</script>`)
	}))
	defer s.Close()
	done := make(chan error, 1)
	go func() { done <- webWindow(s.URL) }()
	select {
	case m := <-got:
		if m != "ok" {
			t.Error("画面の大きさが合っていない: " + m)
		}
	case err := <-done:
		t.Fatal("窓が開かなかった: ", err)
	case <-time.After(40 * time.Second):
		t.Fatal("ページが動かない")
	}
	if !ShowWindow() {
		t.Error("開いている窓が見つからない")
	}
	CloseWindow()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("窓が閉じない")
	}
	if ShowWindow() {
		t.Error("閉じた窓が残っている")
	}
	time.Sleep(2 * time.Second) // WebView2 がファイルを放すのを待つ。
}
