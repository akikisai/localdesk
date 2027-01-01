package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func (p *pc) updateState() (latest string, auto bool, version string) {
	p.t.Helper()
	var s struct {
		Version    string
		AutoUpdate bool
		Update     struct{ Latest string }
	}
	_, b := p.do("GET", "/api/state", nil)
	json.Unmarshal(b, &s)
	return s.Update.Latest, s.AutoUpdate, s.Version
}

func TestUpdateCheck(t *testing.T) {
	var hits atomic.Int64
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		for k := range r.Header {
			if k != "User-Agent" && k != "Accept-Encoding" && k != "Referer" {
				t.Errorf("余計なものを送っている: %s", k)
			}
		}
		http.Redirect(w, r, "/releases/tag/v1.2.0", http.StatusFound)
	}))
	defer src.Close()
	p := startPCOpt(t, "A", func(o *Options) { o.Version, o.UpdateFrom = "1.1.0", src.URL })
	eventually(t, "起動すると自動で確認する", func() bool { l, _, v := p.updateState(); return l == "1.2.0" && v == "1.1.0" })
	n := hits.Load()
	time.Sleep(300 * time.Millisecond)
	if hits.Load() != n {
		t.Error("続けて確認している")
	}
	p.post("/api/update/auto", map[string]any{"On": false}, 200)
	if _, auto, _ := p.updateState(); auto || !p.cfg.ManualUpdate {
		t.Error("自動の確認を止められない")
	}
	p.post("/api/update/check", nil, 200)
	if hits.Load() != n+1 {
		t.Error("手で確認できない")
	}

	// 開発用の組み立てでは、外へ問い合わせない。
	q := startPCOpt(t, "B", func(o *Options) { o.UpdateFrom = src.URL })
	time.Sleep(300 * time.Millisecond)
	if l, _, v := q.updateState(); l != "" || v != "" || hits.Load() != n+1 {
		t.Error("開発版が確認した", l, v)
	}
}

// 更新は、その PC の画面からだけ行える。
func TestUpdateIsOwnerOnly(t *testing.T) {
	p := startPC(t, "A")
	mux := http.NewServeMux()
	p.appRoutes(mux)
	for _, u := range []string{"check", "install", "auto"} {
		if _, pat := mux.Handler(httptest.NewRequest("POST", "/api/update/"+u, nil)); pat != "" {
			t.Error("ほかの端末から呼べる", u, pat)
		}
	}
}
