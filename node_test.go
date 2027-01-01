package main

import (
	"archive/zip"
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type pc struct {
	*Node
	t   *testing.T
	dir string
	c   *http.Client
}

func known(p *pc, tok string) bool {
	c, _ := p.clientByToken(tok)
	return c != nil
}

func startPC(t *testing.T, name string) *pc { return startPCWith(t, name, nil) }

func startPCWith(t *testing.T, name string, mac func(string) string) *pc {
	t.Helper()
	n, err := newNode(Options{MAC: mac, Home: t.TempDir(), Bind: "127.0.0.1", HTTPSPorts: []string{"0"}, HTTPPorts: []string{"0"}, LocalPort: "0", Quiet: true, Tick: 60 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if err := n.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.Stop(); <-n.ended })
	jar, _ := cookiejar.New(nil)
	p := &pc{n, t, filepath.Join(t.TempDir(), "LocalDesk"), &http.Client{Jar: jar}}
	r, err := p.c.Get(n.localURL + "/?k=" + n.cfg.LocalToken)
	if err != nil || r.StatusCode != 200 {
		t.Fatal(err, r)
	}
	p.post("/api/settings", map[string]any{"Name": name, "Workspace": p.dir}, 200)
	return p
}

func (p *pc) do(method, path string, body io.Reader) (int, []byte) {
	p.t.Helper()
	req, _ := http.NewRequest(method, p.localURL+path, body)
	req.Header.Set("X-LocalDesk", "1")
	r, err := p.c.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, b
}

func (p *pc) post(path string, in any, want int) []byte {
	p.t.Helper()
	b, _ := json.Marshal(in)
	code, out := p.do("POST", path, bytes.NewReader(b))
	if code != want {
		p.t.Fatalf("%s: %d %s", path, code, out)
	}
	return out
}

func (p *pc) write(name, body string) {
	p.t.Helper()
	f := filepath.Join(p.dir, name)
	os.MkdirAll(filepath.Dir(f), 0o755)
	if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
		p.t.Fatal(err)
	}
}

func (p *pc) read(name string) string {
	b, err := os.ReadFile(filepath.Join(p.dir, name))
	if err != nil {
		return "<なし>"
	}
	return string(b)
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(12 * time.Second); time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatal("時間内に成立しない: " + what)
}

func (p *pc) files() string {
	var out []string
	filepath.WalkDir(p.dir, func(f string, d os.DirEntry, _ error) error {
		if d.Name() == metaDir {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(p.dir, f)
			out = append(out, compose(rel)+"="+p.read(rel))
		}
		return nil
	})
	slices.Sort(out)
	return strings.Join(out, "|")
}

func pair(t *testing.T, host, joiner *pc) {
	t.Helper()
	joiner.post("/api/pair/start", map[string]string{"Addr": "127.0.0.1:" + host.httpsPort}, 200)
	host.mu.Lock()
	hc := host.pairIn.code
	host.mu.Unlock()
	joiner.mu.Lock()
	jc := joiner.pairOut.code
	joiner.mu.Unlock()
	if hc != jc || len(hc) != 6 {
		t.Fatalf("番号が一致しない %q %q", hc, jc)
	}
	host.post("/api/pair/answer", map[string]any{"Side": "in", "OK": true}, 200)
	joiner.post("/api/pair/answer", map[string]any{"Side": "out", "OK": true}, 200)
	eventually(t, "登録", func() bool {
		joiner.mu.Lock()
		defer joiner.mu.Unlock()
		return joiner.pairOut.state == "done"
	})
}

func same(t *testing.T, what, want string, ps ...*pc) {
	t.Helper()
	for _, p := range ps {
		ok := false
		for end := time.Now().Add(12 * time.Second); time.Now().Before(end) && !ok; time.Sleep(30 * time.Millisecond) {
			ok = p.files() == want
		}
		if !ok {
			t.Fatalf("%s: %s の中身が違う\n got %s\nwant %s", what, p.cfg.Name, p.files(), want)
		}
	}
}

func TestThreePCs(t *testing.T) {
	t.Parallel()
	a, b, c := startPC(t, "Mac-1"), startPC(t, "Mac-2"), startPC(t, "Windows")
	a.write("が.txt", "1")
	pair(t, a, b)
	pair(t, b, c)
	same(t, "追加", "が.txt=1", a, b, c)

	b.write("仕事/メモ.txt", "x")
	same(t, "フォルダの追加", "が.txt=1|仕事/メモ.txt=x", a, b, c)

	c.write("が.txt", "22")
	same(t, "編集", "が.txt=22|仕事/メモ.txt=x", a, b, c)

	a.post("/api/delete", map[string]any{"Paths": []string{"仕事"}}, 200)
	same(t, "フォルダの削除", "が.txt=22", a, b, c)
	eventually(t, "空のフォルダも消える", func() bool {
		_, e1 := os.Stat(filepath.Join(b.dir, "仕事"))
		_, e2 := os.Stat(filepath.Join(c.dir, "仕事"))
		return os.IsNotExist(e1) && os.IsNotExist(e2)
	})
	c.post("/api/restore", map[string]any{"Paths": []string{"仕事/メモ.txt"}}, 200)
	same(t, "復元", "が.txt=22|仕事/メモ.txt=x", a, b, c)

	os.Remove(filepath.Join(a.dir, "が.txt"))
	same(t, "Finder での削除", "仕事/メモ.txt=x", a, b, c)

	// 名前を変えても、入れた端末は変わらない。
	os.Rename(filepath.Join(a.dir, "仕事/メモ.txt"), filepath.Join(a.dir, "仕事/記録.txt"))
	same(t, "名前の変更", "仕事/記録.txt=x", a, b, c)
	e, _ := c.getStore().Get("仕事/記録.txt")
	if e.Origin.Name != "Mac-2" {
		t.Fatalf("入れた端末が変わった: %+v", e.Origin)
	}
}

// 離れている間に両方で変えたときは、どちらの中身も残る。
func TestConflictKeepsBoth(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "A"), startPC(t, "B")
	pair(t, a, b)
	a.write("x.txt", "base")
	same(t, "準備", "x.txt=base", a, b)
	cut := func(p *pc, off bool) {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, q := range p.cfg.Peers {
			if off {
				q.Addr = "127.0.0.1:1"
			} else if p == a {
				q.Addr = "127.0.0.1:" + b.httpsPort
			} else {
				q.Addr = "127.0.0.1:" + a.httpsPort
			}
		}
	}
	cut(a, true)
	cut(b, true)
	a.write("x.txt", "from A")
	time.Sleep(400 * time.Millisecond)
	b.write("x.txt", "from B!")
	time.Sleep(400 * time.Millisecond)
	cut(a, false)
	cut(b, false)
	want := "x (A).txt=from A|x.txt=from B!"
	same(t, "両方残る", want, a, b)
	time.Sleep(500 * time.Millisecond)
	same(t, "増え続けない", want, a, b)
	cut(a, true)
	cut(b, true)
	a.post("/api/delete", map[string]any{"Paths": []string{"x.txt"}}, 200)
	b.write("x.txt", "edited!!")
	time.Sleep(400 * time.Millisecond)
	cut(a, false)
	cut(b, false)
	same(t, "削除より編集を残す", "x (A).txt=from A|x.txt=edited!!", a, b)
}

// 外付けディスクが外れたときに、全件の削除として広めない。
func TestMissingFolderIsNotDeletion(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "A"), startPC(t, "B")
	pair(t, a, b)
	a.write("x.txt", "1")
	same(t, "準備", "x.txt=1", a, b)
	os.Rename(a.dir, a.dir+"-away")
	eventually(t, "気付く", func() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.problem == "missing" })
	time.Sleep(400 * time.Millisecond)
	same(t, "残る", "x.txt=1", b)
	os.Rename(a.dir+"-away", a.dir)
	eventually(t, "再開", func() bool { return a.getStore() != nil })
	b.write("y.txt", "2")
	same(t, "再開後", "x.txt=1|y.txt=2", a, b)
	// 中のファイルから順に消すと、ファイルの削除として扱われるので、フォルダごと動かす。
	os.Rename(a.dir, filepath.Join(t.TempDir(), "捨てた"))
	eventually(t, "気付く", func() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.problem == "missing" })
	a.post("/api/rebuild-folder", map[string]any{}, 200)
	same(t, "作り直し", "x.txt=1|y.txt=2", a, b)
}

// 起動したまま記録だけが失われても、受け取り直してそろう。
func TestIndexLostWhileRunning(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "A"), startPC(t, "B")
	pair(t, a, b)
	a.write("x.txt", "1")
	b.write("y.txt", "2")
	same(t, "準備", "x.txt=1|y.txt=2", a, b)
	away := a.dir + "-away"
	os.Rename(a.dir, away)
	eventually(t, "気付く", func() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.problem == "missing" })
	os.Remove(filepath.Join(away, indexFile))
	os.Remove(filepath.Join(away, "y.txt"))
	os.Rename(away, a.dir)
	same(t, "y が戻る", "x.txt=1|y.txt=2", a, b)
	a.write("z.txt", "3")
	same(t, "続けて届く", "x.txt=1|y.txt=2|z.txt=3", a, b)
}

func TestMoveWorkspace(t *testing.T) {
	t.Parallel()
	a := startPC(t, "A")
	a.write("d/x.txt", "1")
	eventually(t, "取り込み", func() bool { _, ok := a.getStore().Get("d/x.txt"); return ok })
	old := a.dir
	a.dir = filepath.Join(t.TempDir(), "新しい場所")
	a.post("/api/settings", map[string]any{"Workspace": a.dir}, 200)
	same(t, "移動後", "d/x.txt=1", a)
	if b, _ := os.ReadFile(filepath.Join(old, "d/x.txt")); string(b) != "1" {
		t.Fatal("前の場所の中身が消えた")
	}
	home, _ := os.UserHomeDir()
	for _, bad := range []string{home, "/", "相対", filepath.Join(a.dir, "中"), filepath.Dir(a.dir)} {
		a.post("/api/settings", map[string]any{"Workspace": bad}, 409)
	}
}

func TestAutoCopyOff(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "A"), startPC(t, "B")
	b.post("/api/settings", map[string]any{"AutoCopy": false}, 200)
	pair(t, a, b)
	a.write("x.txt", "hello")
	eventually(t, "一覧に出る", func() bool {
		e, ok := b.getStore().Get("x.txt")
		return ok && e.Hash != "" && len(b.holders(e.Hash)) == 1
	})
	time.Sleep(300 * time.Millisecond)
	if b.read("x.txt") != "<なし>" {
		t.Fatal("コピーされた")
	}
	code, body := b.do("GET", "/api/file?path=x.txt", nil)
	if code != 200 || string(body) != "hello" {
		t.Fatal(code, string(body))
	}
	b.post("/api/delete", map[string]any{"Paths": []string{"x.txt"}}, 200)
	same(t, "持っていない PC からの削除", "", a)
}

func phone(t *testing.T, p *pc) (*http.Client, string) {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: p.cfg.Group.pool()}}}, "https://127.0.0.1:" + p.httpsPort
}

func TestPhone(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "A"), startPC(t, "B")
	pair(t, a, b)
	eventually(t, "互いに見える", func() bool { return len(a.peerList(true)) == 1 && len(b.peerList(true)) == 1 })
	c, base := phone(t, a)
	send := func(base, method, path, body string) (int, string) {
		req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
		req.Header.Set("X-LocalDesk", "1")
		r, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		o, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(o)
	}
	for _, p := range []string{"/api/state", "/api/file?path=x", "/peer/index", "/api/settings"} {
		if code, _ := send(base, "GET", p, ""); code != 401 && code != 403 {
			t.Errorf("登録前に %s が %d", p, code)
		}
	}
	// 番号は B に出し、A につないで使う。
	var inv struct{ Code, URL, QR string }
	json.Unmarshal(b.post("/api/invite", nil, 200), &inv)
	if code, _ := send(base, "POST", "/api/join", `{"Code":"000000x","Name":"p","Kind":"iphone"}`); code != 403 {
		t.Fatal("違う番号で通った")
	}
	if code, o := send(base, "POST", "/api/join", fmt.Sprintf(`{"Code":%q,"Name":"私の iPhone","Kind":"iphone"}`, inv.Code)); code != 200 {
		t.Fatal(code, o)
	}
	if code, _ := send(base, "POST", "/api/join", fmt.Sprintf(`{"Code":%q,"Name":"2 台目","Kind":"iphone"}`, inv.Code)); code != 403 {
		t.Fatal("同じ番号を 2 回使えた")
	}
	if code, o := send(base, "PUT", "/api/upload?name="+url.QueryEscape("IMG 1.txt")+"&mtime=1700000000000", "photo"); code != 200 {
		t.Fatal(code, o)
	}
	if code, o := send(base, "PUT", "/api/upload?name="+url.QueryEscape("IMG 1.txt"), "other"); code != 200 || !strings.Contains(o, "IMG 1 (2).txt") {
		t.Fatal(code, o)
	}
	same(t, "スマホから全 PC へ", "IMG 1 (2).txt=other|IMG 1.txt=photo", a, b)
	e, _ := b.getStore().Get("IMG 1.txt")
	if e.Origin.Name != "私の iPhone" || e.Origin.Kind != "iphone" || e.Mtime != 1700000000000 {
		t.Fatalf("%+v", e)
	}
	for _, bad := range []string{"../../evil.txt", ".localdesk/index.json", "/etc/x"} {
		send(base, "PUT", "/api/upload?name="+url.QueryEscape(bad), "z")
		send(base, "PUT", "/api/upload?name=q.txt&dir="+url.QueryEscape(bad), "z")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(filepath.Dir(a.dir)), "evil.txt")); err == nil {
		t.Fatal("共有フォルダの外に書けた")
	}
	if b, _ := os.ReadFile(filepath.Join(a.dir, indexFile)); string(b) == "z" {
		t.Fatal("記録を書き換えられた")
	}
	// PC だけの設定には触れない。
	for _, p := range []string{"/api/settings", "/api/invite", "/api/reveal", "/api/pick-folder", "/api/group/leave"} {
		if code, _ := send(base, "POST", p, "{}"); code != 404 && code != 405 {
			t.Errorf("スマホから %s が %d", p, code)
		}
	}
	// 引き継いだ PC にも、同じ登録でそのまま入れる。
	u, _ := url.Parse(base)
	eventually(t, "登録が B に届く", func() bool {
		ck := c.Jar.Cookies(u)
		return len(ck) == 1 && known(b, ck[0].Value)
	})
	_, o := send(base, "POST", "/api/zip", `{"Paths":["IMG 1.txt","IMG 1 (2).txt"]}`)
	var zu struct{ URL string }
	json.Unmarshal([]byte(o), &zu)
	_, o = send(base, "GET", zu.URL, "")
	z, err := zip.NewReader(strings.NewReader(o), int64(len(o)))
	if err != nil || len(z.File) != 2 {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("POST", base+"/api/delete", strings.NewReader(`{"Paths":["IMG 1.txt"]}`))
	if r, _ := c.Do(req); r.StatusCode != 403 {
		t.Fatal("ヘッダーなしで消せた")
	}
	b.post("/api/devices/remove", map[string]string{"ID": e.Origin.ID}, 200)
	eventually(t, "登録の解除", func() bool { code, _ := send(base, "GET", "/api/state", ""); return code == 401 })
}

func TestHTMLIsNeverShownInline(t *testing.T) {
	t.Parallel()
	a := startPC(t, "A")
	for _, n := range []string{"a.html", "a.svg", "a.js"} {
		a.do("PUT", "/api/upload?name="+n, strings.NewReader("<script>1</script>"))
		r, _ := a.c.Get(a.localURL + "/api/file?path=" + n)
		if r.Header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(r.Header.Get("Content-Disposition"), "attachment") {
			t.Errorf("%s: %v", n, r.Header)
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 900, 600)))
	a.do("PUT", "/api/upload?name=a.png", &buf)
	e, _ := a.getStore().Get("a.png")
	code, b := a.do("GET", "/api/thumb?ext=.png&hash="+e.Hash, nil)
	img, _, err := image.Decode(bytes.NewReader(b))
	if code != 200 || err != nil || img.Bounds().Dx() != 480 {
		t.Fatal(code, err)
	}
}

func TestNames(t *testing.T) {
	for in, want := range map[string]string{"か\u3099は\u309a.txt": "がぱ.txt", "a/b:c?.txt": "a_b_c_.txt", "CON.txt": "_CON.txt", "..": "名称未設定", "x. ": "x", "ハ\u309aタ\u3099ウ\u3099": "パダヴ"} {
		if got := cleanName(in); got != want {
			t.Errorf("%q → %q、期待は %q", in, got, want)
		}
	}
	for _, bad := range []string{"", "..", "../x", "/x", "a//b", "a/../b", ".x", "a/.b", `a\b`} {
		if validPath(bad) {
			t.Errorf("%q が通った", bad)
		}
	}
}

func TestNameTakeover(t *testing.T) {
	t.Parallel()
	n := startPC(t, "A").Node
	other := beacon{ID: "zzz", Name: "B", Kind: "mac", Port: "1", Started: n.started - 1000, Group: n.cfg.Group.ID}
	n.onBeacon(other, "127.0.0.1")
	if !n.ownsName() {
		t.Fatal("署名の無い知らせを信じた")
	}
	other.MAC = other.sign(n.cfg.Group.Secret)
	n.onBeacon(other, "127.0.0.1")
	if n.ownsName() {
		t.Fatal("先に起動した PC に譲らない")
	}
	other.Bye = true
	other.MAC = other.sign(n.cfg.Group.Secret)
	n.onBeacon(other, "127.0.0.1")
	if !n.ownsName() {
		t.Fatal("終了した PC から引き継がない")
	}
	q := append([]byte{0, 7, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0}, encodeName("LocalDesk.local")...)
	q = append(q, 0, 1, 0x80, 1)
	if ask, uni, _, id := parseQuery(q); !ask || !uni || id != 7 {
		t.Fatal("問い合わせを読めない")
	}
	for i := range q {
		parseQuery(q[:i])
	}
}

// どちらから「つなぐ」を押しても、すでにいる仲間と iPhone が外れない。
func TestPairFromEitherSide(t *testing.T) {
	t.Parallel()
	a, b, c := startPC(t, "A"), startPC(t, "B"), startPC(t, "C")
	r, err := http.Get("http://127.0.0.1:" + a.httpPort + "/localdesk.mobileconfig")
	if err != nil || r.StatusCode != 200 {
		t.Fatal(err)
	}
	group := a.cfg.Group.ID
	pair(t, b, a)
	pair(t, c, a)
	a.write("x.txt", "1")
	same(t, "仲間がいる側から押す", "x.txt=1", a, b, c)
	c.write("y.txt", "2")
	same(t, "後から加えた PC からも届く", "x.txt=1|y.txt=2", a, b, c)
	for _, p := range []*pc{a, b, c} {
		eventually(t, p.cfg.Name+" が同じ組のまま 2 台を知る", func() bool {
			p.mu.Lock()
			defer p.mu.Unlock()
			return p.cfg.Group.ID == group && len(p.cfg.Peers) == 2
		})
	}
	d := startPC(t, "D")
	d.addClient("iPhone", "iphone")
	d.post("/api/pair/start", map[string]string{"Addr": "127.0.0.1:" + a.httpsPort}, 409)
	d.post("/api/group/leave", map[string]any{}, 200)
	pair(t, a, d)
	same(t, "やり直したあとは入れる", "x.txt=1|y.txt=2", d)
}

// 名前の変更と移動が全 PC に届き、入れた端末の情報が残り、ゴミ箱に古い名前が出ない。
func TestMove(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "A"), startPC(t, "B")
	pair(t, a, b)
	a.write("旅行/写真/1.txt", "one")
	a.write("メモ.txt", "memo")
	same(t, "はじめ", "メモ.txt=memo|旅行/写真/1.txt=one", a, b)
	mv := func(p *pc, from, to string, want int) {
		t.Helper()
		p.post("/api/move", map[string]any{"Items": []map[string]string{{"From": from, "To": to}}}, want)
	}
	mv(b, "旅行", "京都", 200)
	same(t, "フォルダの名前", "メモ.txt=memo|京都/写真/1.txt=one", a, b)
	mv(b, "メモ.txt", "京都/メモ.txt", 200)
	same(t, "フォルダへ移動", "京都/メモ.txt=memo|京都/写真/1.txt=one", a, b)
	mv(a, "京都/メモ.txt", "京都/MEMO.txt", 200)
	mv(a, "京都/MEMO.txt", "京都/memo.txt", 200)
	same(t, "大文字と小文字だけの変更", "京都/memo.txt=memo|京都/写真/1.txt=one", a, b)
	mv(a, "京都", "京都/写真/中", 409)
	mv(a, "京都/memo.txt", "京都/写真", 409)
	mv(a, "京都/memo.txt", "../外.txt", 409)
	mv(a, "京都/memo.txt", "京都/.隠す", 409)
	mv(a, "無い.txt", "x.txt", 404)
	a.post("/api/newfile", map[string]string{"Path": "京都/新規.md"}, 200)
	a.post("/api/newfile", map[string]string{"Path": "京都/新規.md"}, 409)
	same(t, "空のファイル", "京都/memo.txt=memo|京都/写真/1.txt=one|京都/新規.md=", a, b)
	time.Sleep(300 * time.Millisecond)
	for _, p := range []*pc{a, b} {
		p.getStore().SweepTrash()
		st := p.state(session{})
		if n := len(st["trash"].([]fileView)); n != 0 {
			t.Errorf("%s: ゴミ箱に %d 件出ている", p.cfg.Name, n)
		}
		if e, _ := p.getStore().Get("京都/写真/1.txt"); e.Origin.Name != "A" {
			t.Errorf("%s: 入れた端末が %q", p.cfg.Name, e.Origin.Name)
		}
		if _, err := os.Stat(filepath.Join(p.dir, "旅行")); err == nil {
			t.Errorf("%s: 古いフォルダが残った", p.cfg.Name)
		}
	}
	same(t, "片付けのあと", "京都/memo.txt=memo|京都/写真/1.txt=one|京都/新規.md=", a, b)
}

// 同じ iPhone の Safari と Chrome は 1 台にまとまり、解除すると両方とも入れなくなる。
func TestSamePhone(t *testing.T) {
	t.Parallel()
	mac := "3a:00:00:00:00:01"
	var mu sync.Mutex
	a := startPCWith(t, "A", func(string) string { mu.Lock(); defer mu.Unlock(); return mac })
	browser := func(name string) func(method, path, body string) (int, string) {
		c, base := phone(t, a)
		send := func(method, path, body string) (int, string) {
			req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
			req.Header.Set("X-LocalDesk", "1")
			r, err := c.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Body.Close()
			o, _ := io.ReadAll(r.Body)
			return r.StatusCode, string(o)
		}
		var hint struct {
			Name  string
			Known bool
		}
		_, o := send("GET", "/api/join-hint?kind=iphone", "")
		json.Unmarshal([]byte(o), &hint)
		if hint.Name != name {
			t.Errorf("名前の候補が %q（%q のはず）", hint.Name, name)
		}
		var inv struct{ Code string }
		json.Unmarshal(a.post("/api/invite", nil, 200), &inv)
		if code, o := send("POST", "/api/join", fmt.Sprintf(`{"Code":%q,"Name":%q,"Kind":"iphone"}`, inv.Code, hint.Name)); code != 200 {
			t.Fatal(code, o)
		}
		return send
	}
	phones := func() (ids, names []string) {
		for _, d := range a.state(session{})["devices"].([]deviceView) {
			if !d.PC {
				ids, names = append(ids, d.ID), append(names, d.Name)
			}
		}
		return
	}
	safari := browser("iPhone")
	ids, _ := phones()
	a.post("/api/devices/rename", map[string]string{"ID": ids[0], "Name": "aki"}, 200)
	chrome := browser("aki")
	if _, names := phones(); strings.Join(names, ",") != "aki" {
		t.Fatal("1 台にまとまらない", names)
	}
	chrome("PUT", "/api/upload?name=c.txt", "c")
	if f := a.state(session{})["files"].([]fileView); len(f) != 1 || f[0].Origin.ID != ids[0] {
		t.Fatalf("入れた端末が別になった %+v", f)
	}
	mu.Lock()
	mac = "3a:00:00:00:00:02"
	mu.Unlock()
	other := browser("iPhone")
	if _, names := phones(); len(names) != 2 {
		t.Fatal("別の iPhone がまとまった", names)
	}
	a.post("/api/devices/remove", map[string]string{"ID": ids[0]}, 200)
	for name, c := range map[string]func(string, string, string) (int, string){"Safari": safari, "Chrome": chrome} {
		if code, _ := c("GET", "/api/state", ""); code != 401 {
			t.Errorf("解除した %s が %d", name, code)
		}
	}
	if code, _ := other("GET", "/api/state", ""); code != 200 {
		t.Error("別の iPhone まで解除された", code)
	}
}

func TestParseMAC(t *testing.T) {
	for in, want := range map[string]string{
		"? (192.0.2.9) at 3a:1:b:cc:d:ee on en0 ifscope [ethernet]": "3a:01:0b:cc:0d:ee",
		"  192.0.2.9           3A-01-0B-CC-0D-EE     動的":            "3a:01:0b:cc:0d:ee",
		"? (192.0.2.9) at (incomplete) on en0 ifscope [ethernet]":   "",
	} {
		if got := parseMAC(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

// 画面で編集した文章が全 PC に届き、先に変わっていたときは上書きしない。
func TestWriteText(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "A"), startPC(t, "B")
	pair(t, a, b)
	a.write("メモ.md", "1")
	same(t, "はじめ", "メモ.md=1", a, b)
	e, _ := b.getStore().Get("メモ.md")
	save := func(p *pc, base, text string, want int) string {
		t.Helper()
		var out struct{ Hash string }
		json.Unmarshal(p.post("/api/text", map[string]string{"Path": "メモ.md", "Base": base, "Text": text}, want), &out)
		return out.Hash
	}
	h := save(b, e.Hash, "2", 200)
	h = save(b, h, "3", 200)
	same(t, "B の編集", "メモ.md=3", a, b)
	save(a, e.Hash, "古い画面から", 412)
	save(a, h, "4", 200)
	same(t, "A の編集", "メモ.md=4", a, b)
	n, _ := a.getStore().Get("メモ.md")
	if n.Origin.Name != "A" || n.AddedAt != e.AddedAt {
		t.Fatalf("追加元か追加日時が変わった %+v", n)
	}
	// ほかの PC のアプリで編集しても、追加元は変わらない。
	b.write("メモ.md", "B のアプリ")
	same(t, "B のアプリの編集", "メモ.md=B のアプリ", a, b)
	if n, _ = a.getStore().Get("メモ.md"); n.Origin.Name != "A" || n.AddedAt != e.AddedAt || n.By.Name != "B" {
		t.Fatalf("追加元か追加日時が変わった %+v", n)
	}
	// 別のアプリが書いた直後も上書きしない。
	a.write("メモ.md", "別のアプリ")
	a.post("/api/text", map[string]string{"Path": "メモ.md", "Base": n.Hash, "Text": "5"}, 412)
	same(t, "別のアプリの編集が残る", "メモ.md=別のアプリ", a, b)
	a.post("/api/text", map[string]string{"Path": "無い.md", "Base": "", "Text": "x"}, 404)
}

// 手元のファイルとフォルダを貼り付けると、複製が全 PC に届き、元は変わらない。
func TestImport(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "A"), startPC(t, "B")
	pair(t, a, b)
	a.write("箱/メモ.md", "1")
	a.write("箱/中/深い.txt", "2")
	a.write("外.txt", "3")
	same(t, "はじめ", "外.txt=3|箱/メモ.md=1|箱/中/深い.txt=2", a, b)
	st := a.getStore()
	who := Origin{Name: "A"}
	full, err := st.fullPaths([]string{"箱", "外.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Import("箱", full[:1], who, nil, " のコピー"); err == nil {
		t.Fatal("自分の中へコピーできてしまった")
	}
	if got, err := st.Import("箱", full[1:], who, nil, " のコピー"); err != nil || got[0] != "箱/外.txt" {
		t.Fatal(got, err)
	}
	for _, want := range []string{"外 のコピー.txt", "外 のコピー 2.txt"} {
		if got, err := st.Import("", full[1:], who, nil, " のコピー"); err != nil || got[0] != want {
			t.Fatal(got, err)
		}
	}
	// 共有フォルダの外から。隠しファイルとリンクは持ち込まない。
	out := t.TempDir()
	os.MkdirAll(filepath.Join(out, "資料", "図"), 0o755)
	os.WriteFile(filepath.Join(out, "資料", "図", "a.txt"), []byte("4"), 0o644)
	os.WriteFile(filepath.Join(out, "資料", ".DS_Store"), []byte("x"), 0o644)
	os.Symlink("/etc/hosts", filepath.Join(out, "資料", "リンク"))
	if got, err := st.Import("", []string{filepath.Join(out, "資料")}, who, nil, " のコピー"); err != nil || got[0] != "資料" {
		t.Fatal(got, err)
	}
	same(t, "貼り付け後", "外 のコピー 2.txt=3|外 のコピー.txt=3|外.txt=3|箱/メモ.md=1|箱/中/深い.txt=2|箱/外.txt=3|資料/図/a.txt=4", a, b)
}
