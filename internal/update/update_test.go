package update

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"1.1.0", "1.1.1", true}, {"1.9.0", "1.10.0", true}, {"1.10.0", "1.9.9", false}, {"2.0.0", "1.9.9", false}, {"1.1.0", "1.1.0", false}, {"", "1.0.0", false}, {"1.0.0", "1.0", false}, {"1.0.0", "x", false}} {
		if newer(c.a, c.b) != c.want {
			t.Errorf("%s と %s", c.a, c.b)
		}
	}
}

// site は、GitHub の Releases と同じ返し方をする、仮の配布元。
type site struct {
	*httptest.Server
	latest string
	zip    []byte
	sums   string
	hits   atomic.Int64
}

func newSite(t *testing.T, latest string, zip []byte) *site {
	h := sha256.Sum256(zip)
	s := &site{latest: latest, zip: zip, sums: "00  other.zip\n" + hex.EncodeToString(h[:]) + "  " + asset + "\n"}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.hits.Add(1)
		switch r.URL.Path {
		case "/releases/latest":
			if s.latest == "" {
				http.NotFound(w, r)
				return
			}
			http.Redirect(w, r, "/releases/tag/v"+s.latest, http.StatusFound)
		case "/releases/download/v" + s.latest + "/SHA256SUMS":
			fmt.Fprint(w, s.sums)
		case "/releases/download/v" + s.latest + "/" + asset:
			http.Redirect(w, r, "/file", http.StatusFound)
		case "/file":
			w.Write(s.zip)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func TestCheck(t *testing.T) {
	s := newSite(t, "1.2.0", nil)
	var told atomic.Int64
	u := New("1.1.0", s.URL, "/x/LocalDesk.app/Contents/MacOS/localdesk", func() { told.Add(1) })
	if err := u.Check(t.Context()); err != nil || u.View().Latest != "1.2.0" {
		t.Fatal(err, u.View())
	}
	u.Check(t.Context())
	if told.Load() != 1 {
		t.Error("変わっていないのに知らせた", told.Load())
	}
	s.latest = "1.1.0"
	if err := u.Check(t.Context()); err != nil || u.View().Latest != "" {
		t.Error("同じ版を新しいとした", err, u.View())
	}
	if err := u.Install(t.Context()); err == nil {
		t.Error("新しい版が無いのに始めた")
	}
	for _, bad := range []string{"", "1.2", "../../x", "1.2.0-beta"} {
		s.latest = bad
		if u.Check(t.Context()) == nil || u.View().Latest != "" {
			t.Errorf("読めない版 %q を受け入れた", bad)
		}
	}
}

// 暗号化された配布元から、暗号化の無い場所へ転送されたら従わない。
func TestNoDowngrade(t *testing.T) {
	plain := newSite(t, "1.2.0", nil)
	s := httptest.NewTLSServer(http.RedirectHandler(plain.URL+"/file", http.StatusFound))
	defer s.Close()
	u := New("1.1.0", s.URL, "", func() {})
	u.client.Transport = s.Client().Transport
	if _, err := u.fetch(t.Context(), s.URL+"/a", &bytes.Buffer{}, 100, nil); err == nil || plain.hits.Load() != 0 {
		t.Error("暗号化の無い場所から受け取った", err)
	}
}

func TestSwapRestores(t *testing.T) {
	d := t.TempDir()
	cur := filepath.Join(d, "app")
	os.WriteFile(cur, []byte("old"), 0o600)
	if swap(filepath.Join(d, "none"), cur, filepath.Join(d, "old")) == nil {
		t.Fatal("無いものに入れ替えた")
	}
	if b, _ := os.ReadFile(cur); string(b) != "old" {
		t.Errorf("元に戻っていない: %q", b)
	}
}

// Windows では、動いている exe と同じ場所で名前を変えて入れ替える。
func TestUnpackExe(t *testing.T) {
	d := t.TempDir()
	make := func(names ...string) string {
		p := filepath.Join(d, "a.zip")
		f, _ := os.Create(p)
		z := zip.NewWriter(f)
		for _, n := range names {
			w, _ := z.Create(n)
			w.Write([]byte(n))
		}
		z.Close()
		f.Close()
		return p
	}
	if _, err := unpackExe(make("../LocalDesk.exe", "x/LocalDesk.exe"), d); err == nil {
		t.Error("別の場所のものを取り出した")
	}
	next, err := unpackExe(make("LocalDesk.exe"), d)
	if err != nil {
		t.Fatal(err)
	}
	cur := filepath.Join(d, "now.exe")
	os.WriteFile(cur, []byte("old"), 0o755)
	if err := swap(next, cur, filepath.Join(d, "old")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(cur); string(b) != "LocalDesk.exe" {
		t.Errorf("入れ替わっていない: %q", b)
	}
}
