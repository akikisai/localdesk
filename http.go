package main

import (
	"archive/zip"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed web
var webFS embed.FS

// hub は、開いている画面に「変わった」とだけ知らせる。中身は画面が取り直す。
type hub struct {
	mu   sync.Mutex
	subs map[chan struct{}]string
}

func newHub() *hub { return &hub{subs: map[chan struct{}]string{}} }

func (h *hub) notify() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (h *hub) join(id string) chan struct{} {
	c := make(chan struct{}, 1)
	h.mu.Lock()
	h.subs[c] = id
	h.mu.Unlock()
	h.notify()
	return c
}

func (h *hub) leave(c chan struct{}) {
	h.mu.Lock()
	delete(h.subs, c)
	h.mu.Unlock()
	h.notify()
}

func (h *hub) online() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	set := map[string]bool{}
	for _, id := range h.subs {
		if id != "" {
			set[id] = true
		}
	}
	return slices.Sorted(maps.Keys(set))
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

type session struct {
	who   Origin
	local bool
}

type ctxKey struct{}

func sess(r *http.Request) session {
	s, _ := r.Context().Value(ctxKey{}).(session)
	return s
}

const csp = "default-src 'self'; img-src 'self' blob: data:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

func secure(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", csp)
		// ほかのサイトが、ログイン済みのブラウザーを使って操作するのを防ぐ。
		// この名前のヘッダーは、よそのページからは付けられない。
		if r.Method != "GET" && r.Method != "HEAD" && !strings.HasPrefix(r.URL.Path, "/peer/") && !strings.HasPrefix(r.URL.Path, "/pair/") && r.Header.Get("X-LocalDesk") != "1" {
			fail(w, http.StatusForbidden, "この操作はできません")
			return
		}
		h.ServeHTTP(w, r)
	})
}

func (n *Node) localHandler(host string) http.Handler {
	mux := http.NewServeMux()
	n.appRoutes(mux)
	n.ownerRoutes(mux)
	_, port, _ := net.SplitHostPort(host)
	cookie := "localdesk_" + port
	return secure(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// よそのサイトが名前解決を差し替えて 127.0.0.1 に届く手口を防ぐ。
		if r.Host != host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if k := r.URL.Query().Get("k"); k != "" && r.URL.Path == "/" && sameSecret(k, n.cfg.LocalToken) {
			http.SetCookie(w, &http.Cookie{Name: cookie, Value: k, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		c, err := r.Cookie(cookie)
		if err != nil || !sameSecret(c.Value, n.cfg.LocalToken) {
			http.Error(w, "アプリから開いてください", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, session{n.self(), true})))
	}))
}

const clientCookie = "__Host-localdesk"

func (n *Node) lanHandler() http.Handler {
	app := http.NewServeMux()
	n.appRoutes(app)
	open := http.NewServeMux()
	n.peerRoutes(open)
	n.pairRoutes(open)
	open.HandleFunc("GET /join", func(w http.ResponseWriter, r *http.Request) { serveWeb(w, r, "join.html") })
	open.HandleFunc("GET /web/", serveAsset)
	open.HandleFunc("POST /api/join", n.join)
	open.HandleFunc("GET /api/join-hint", n.joinHint)
	open.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		c, _ := r.Cookie(clientCookie)
		var own, cl *Client
		if c != nil {
			own, cl = n.clientByToken(c.Value)
		}
		if cl == nil {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				fail(w, http.StatusUnauthorized, "このデバイスは登録されていません")
			} else {
				http.Redirect(w, r, "/join", http.StatusSeeOther)
			}
			return
		}
		go n.noteSeen(own.ID, remoteIP(r))
		s := session{who: Origin{cl.ID, cl.Name, cl.Kind}}
		app.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, s)))
	})
	return secure(lanOnly(open))
}

func remoteIP(r *http.Request) string {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	return ip
}

// lanOnly は、インターネット側から届いた接続を断る。
func lanOnly(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		ok := ip != nil && isLAN(ip)
		if ip != nil && !ok {
			for _, a := range lanAddrs() {
				ok = ok || a.net.Contains(ip)
			}
		}
		if !ok {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// setupHandler は、証明書を入れる前の端末に案内だけを見せる。ファイルは一切扱わない。
func (n *Node) setupHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /setup", func(w http.ResponseWriter, r *http.Request) { serveWeb(w, r, "setup.html") })
	mux.HandleFunc("GET /web/", serveAsset)
	mux.HandleFunc("GET /setup/info", func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		writeJSON(w, map[string]string{"name": n.lanURL("https", hostName), "ip": n.lanURL("https", host)})
	})
	mux.HandleFunc("GET /localdesk.mobileconfig", func(w http.ResponseWriter, r *http.Request) {
		n.mu.Lock()
		g := n.cfg.Group
		if !n.cfg.CertGiven {
			n.cfg.CertGiven = true
			n.save()
		}
		n.mu.Unlock()
		w.Header().Set("Content-Type", "application/x-apple-aspen-config")
		w.Header().Set("Content-Disposition", `attachment; filename="localdesk.mobileconfig"`)
		w.Write(g.profile())
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
	})
	return secure(lanOnly(mux))
}

func serveWeb(w http.ResponseWriter, r *http.Request, name string) {
	b, err := webFS.ReadFile("web/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(b)
}

func serveAsset(w http.ResponseWriter, r *http.Request) {
	serveWeb(w, r, strings.TrimPrefix(path.Clean(r.URL.Path), "/web/"))
}

func (n *Node) join(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code, Name, Kind string }
	if json.NewDecoder(io.LimitReader(r.Body, 2000)).Decode(&in) != nil {
		fail(w, http.StatusBadRequest, "入力を読めませんでした")
		return
	}
	switch n.checkInvite(strings.TrimSpace(in.Code)) {
	case "ok":
	case "wrong":
		fail(w, http.StatusForbidden, "番号が一致しません")
		return
	default:
		fail(w, http.StatusForbidden, "番号の有効期限が切れています。PC の「デバイスを追加」で新しい番号を発行してください")
		return
	}
	name := cleanName(in.Name)
	if rs := []rune(name); len(rs) > 30 {
		name = string(rs[:30])
	}
	if !slices.Contains([]string{"iphone", "ipad", "android", "mac", "windows"}, in.Kind) {
		in.Kind = "other"
	}
	c, tok, err := n.addClient(name, in.Kind)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	http.SetCookie(w, &http.Cookie{Name: clientCookie, Value: tok, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 400 * 86400})
	n.noteSeen(c.ID, remoteIP(r))
	writeJSON(w, map[string]string{"id": c.ID})
}

type deviceView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	PC       bool   `json:"pc"`
	Self     bool   `json:"self"`
	Online   bool   `json:"online"`
	AutoCopy bool   `json:"autoCopy"`
}

type fileView struct {
	Path    string   `json:"path"`
	Fix     string   `json:"fix,omitempty"`
	Dir     bool     `json:"dir,omitempty"`
	Size    int64    `json:"size"`
	Mtime   int64    `json:"mtime"`
	Hash    string   `json:"hash,omitempty"`
	Origin  Origin   `json:"origin"`
	AddedAt int64    `json:"addedAt"`
	On      []string `json:"on"`
	Ready   bool     `json:"ready"`

	DeletedAt int64   `json:"deletedAt,omitempty"`
	DeletedBy *Origin `json:"deletedBy,omitempty"`
}

// langLocked は、その端末で選んだ表示言語を返す。空なら、端末の言語に合わせる。
func (n *Node) langLocked(s session) string {
	if s.local {
		return n.cfg.Lang
	}
	if c := n.cfg.Clients[s.who.ID]; c != nil {
		return n.mainOf(c).Lang
	}
	return ""
}

func (n *Node) setLang(s session, v string) error {
	if !slices.Contains([]string{"", "ja", "en", "zh"}, v) {
		return errors.New("入力を読めませんでした")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if s.local {
		n.cfg.Lang = v
	} else if c := n.cfg.Clients[s.who.ID]; c != nil {
		n.editClient(n.mainOf(c).ID, func(c *Client) { c.Lang = v })
	}
	return n.save()
}

// tourLocked は、その端末に使い方の案内をまだ見せていなければ true を返す。
func (n *Node) tourLocked(s session) bool {
	if s.local {
		return !n.cfg.Toured
	}
	c := n.cfg.Clients[s.who.ID]
	return c != nil && !n.mainOf(c).Toured
}

func (n *Node) setToured(s session) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if s.local {
		n.cfg.Toured = true
	} else if c := n.cfg.Clients[s.who.ID]; c != nil {
		n.editClient(n.mainOf(c).ID, func(c *Client) { c.Toured = true })
	}
	return n.save()
}

// words は、PC 側で名前や案内に使う言葉。画面の文は web/i18n.js にある。
var words = map[string][3]string{
	"copy": {" のコピー", " copy", " 的副本"},
	"shot": {"貼り付けた画像.png", "Pasted image.png", "粘贴的图片.png"},
	"memo": {"メモ", "Note", "备忘录"},
	"pick": {"共有するフォルダを選択してください", "Choose a folder to share", "请选择要共享的文件夹"},
}

// word は、操作している画面の言語に合う言葉を返す。
func word(r *http.Request, k string) string {
	i := 0
	if r != nil {
		i = max(0, slices.Index([]string{"ja", "en", "zh"}, r.Header.Get("X-Lang")))
	}
	return words[k][i]
}

func (n *Node) state(s session) map[string]any {
	st := n.getStore()
	var entries []Entry
	if st != nil {
		entries = st.Snapshot()
	}
	clients := n.clientList()
	online := n.hub.online()

	n.mu.Lock()
	defer n.mu.Unlock()
	self := n.selfLocked()
	devs := []deviceView{{self.ID, self.Name, self.Kind, true, true, true, n.cfg.AutoCopy}}
	names := map[string]Origin{self.ID: self}
	peers := slices.SortedFunc(maps.Values(n.cfg.Peers), func(a, b *Peer) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })
	for _, p := range peers {
		up := n.aliveLocked(p.ID)
		devs = append(devs, deviceView{p.ID, p.Name, p.Kind, true, false, up, p.AutoCopy})
		names[p.ID] = Origin{p.ID, p.Name, p.Kind}
		if up {
			online = append(online, n.peers[p.ID].online...)
		}
	}
	for _, c := range clients {
		m := n.mainOf(c)
		names[c.ID] = Origin{m.ID, m.Name, m.Kind}
		if !c.Revoked && c.Main == "" {
			devs = append(devs, deviceView{c.ID, c.Name, c.Kind, false, false, slices.Contains(online, c.ID), false})
		}
	}
	fresh := func(o Origin) Origin {
		if v, ok := names[o.ID]; ok {
			return v
		}
		return o
	}
	files, trash := []fileView{}, []fileView{}
	win := slices.ContainsFunc(devs, func(d deviceView) bool { return d.PC && d.Kind == "windows" })
	limit := time.Now().Add(-trashKeep).UnixMilli()
	for _, e := range entries {
		if e.Deleted && (e.Dir || e.Purged || e.DeletedAt < limit) {
			continue
		}
		v := fileView{Path: e.Path, Dir: e.Dir, Size: e.Size, Mtime: e.Mtime, Hash: e.Hash, Origin: fresh(e.Origin), AddedAt: e.AddedAt, On: []string{}}
		if e.avail() {
			v.On, v.Ready = append(v.On, self.ID), true
		}
		for _, p := range peers {
			if ps := n.peers[p.ID]; ps != nil && !e.Dir {
				if h, ok := ps.avail[key(e.Path)]; ok && h == e.Hash {
					v.On = append(v.On, p.ID)
					v.Ready = v.Ready || n.aliveLocked(p.ID)
				}
			}
		}
		if e.Deleted {
			if v.Ready {
				by := fresh(e.By)
				v.DeletedAt, v.DeletedBy = e.DeletedAt, &by
				trash = append(trash, v)
			}
			continue
		}
		// Mac では付けられても Windows で使えない名前は、そのままでは届かない。
		if name := path.Base(e.Path); win && cleanName(name) != name {
			v.Fix = cleanName(name)
		}
		files = append(files, v)
	}
	// 送っている間も書き換わるので、いまの値を写して渡す。
	var moving *transfer
	if n.xfer != nil {
		x := *n.xfer
		moving = &x
	}
	out := map[string]any{
		"me": s.who, "lang": n.langLocked(s), "tour": n.tourLocked(s), "local": s.local, "host": self, "setup": n.cfg.Workspace == "", "problem": n.problem,
		"devices": devs, "files": files, "trash": trash, "transfer": moving, "full": n.full, "lanError": n.lanErr,
	}
	if s.local {
		out["workspace"] = n.cfg.Workspace
		out["linked"] = n.members() > 0
		found := []map[string]string{}
		for id, b := range n.found {
			if time.Since(b.seen) < b.keep {
				found = append(found, map[string]string{"id": id, "name": b.Name, "kind": b.Kind, "addr": b.addr})
			}
		}
		slices.SortFunc(found, func(a, b map[string]string) int { return strings.Compare(a["name"], b["name"]) })
		out["found"] = found
		out["inviteActive"] = n.invite != nil && time.Now().Before(n.invite.until)
		if p := n.pairIn; p != nil && p.code != "" && !p.approved && !p.declined && time.Now().Before(p.until) {
			out["pairIn"] = map[string]any{"name": p.name, "code": p.code, "give": p.give}
		}
		if p := n.pairOut; p != nil {
			out["pairOut"] = map[string]any{"name": p.name, "code": p.code, "state": p.state, "msg": p.msg, "ok": p.okHere, "give": p.give}
		}
	}
	return out
}

// shown は、画面の中でそのまま開いてよい種類を返す。
// HTML や SVG は中のスクリプトが共有フォルダの権限で動くので、必ず保存扱いにする。
func shown(ext string) (string, bool) {
	t, ok := map[string]string{
		".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp",
		".heic": "image/heic", ".heif": "image/heif", ".avif": "image/avif", ".bmp": "image/bmp",
		".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm",
		".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".wav": "audio/wav", ".aac": "audio/aac",
		".pdf": "application/pdf",
	}[strings.ToLower(ext)]
	return t, ok
}

// openable は、画面から既定のアプリで開いてよい種類を表す。
// ほかの端末から届いたプログラムを、確かめずに実行してしまわないよう、書類と画像などに限る。
var openable = func() map[string]bool {
	m := map[string]bool{}
	for _, e := range strings.Fields(".txt .md .csv .log .json .pdf .jpg .jpeg .png .gif .webp .heic .heif .avif .bmp .mp4 .m4v .mov .webm .mp3 .m4a .wav .aac .docx .xlsx .pptx .pages .numbers .key") {
		m[e] = true
	}
	return m
}()

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "入力を読めませんでした")
		return false
	}
	return true
}

func (n *Node) needStore(w http.ResponseWriter) *Store {
	st := n.getStore()
	if st == nil {
		fail(w, http.StatusServiceUnavailable, errGone.Error())
	}
	return st
}

func reply(w http.ResponseWriter, err error) {
	if err != nil {
		code := http.StatusConflict
		if errors.Is(err, errNotFound) {
			code = http.StatusNotFound
		}
		fail(w, code, plain(err).Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// plain は、OS が返す英語のエラーを、次にすることが分かる文に変える。
func plain(err error) error {
	var no syscall.Errno
	if !errors.As(err, &no) {
		return err
	}
	win := runtime.GOOS == "windows"
	switch {
	case errors.Is(err, syscall.ENOSPC), win && (no == 39 || no == 112):
		return errFull
	case win && (no == 32 || no == 33):
		return errors.New("ほかのアプリで開いているため、変更できません。閉じてからもう一度お試しください")
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EROFS):
		return errors.New("共有フォルダに書き込めません。フォルダのアクセス権を確認してください")
	case errors.Is(err, syscall.ENAMETOOLONG):
		return errors.New("名前が長すぎます。短くしてからもう一度お試しください")
	}
	log.Print(err)
	return errors.New("処理を完了できませんでした")
}

var errFull = errors.New("PC の空き容量が足りません")

type zipTicket struct {
	entries []Entry
	until   time.Time
}

func (n *Node) appRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { serveWeb(w, r, "index.html") })
	mux.HandleFunc("GET /web/", serveAsset)
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, n.state(sess(r))) })

	mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) {
		s := sess(r)
		id := s.who.ID
		if s.local {
			id = ""
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		rc := http.NewResponseController(w)
		c := n.hub.join(id)
		defer n.hub.leave(c)
		io.WriteString(w, "data: 1\n\n")
		rc.Flush()
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-n.quit:
				return
			case <-t.C:
				// 登録を外された端末への知らせは、ここで止める。
				if !s.local && !n.clientActive(s.who.ID) {
					return
				}
				io.WriteString(w, ": .\n\n")
			case <-c:
				time.Sleep(60 * time.Millisecond)
				select {
				case <-c:
				default:
				}
				io.WriteString(w, "data: 1\n\n")
			}
			if rc.Flush() != nil {
				return
			}
		}
	})

	mux.HandleFunc("PUT /api/upload", func(w http.ResponseWriter, r *http.Request) {
		st := n.needStore(w)
		if st == nil {
			return
		}
		defer n.busy()()
		q := r.URL.Query()
		dir := compose(q.Get("dir"))
		if dir != "" {
			dir = portableName(dir)
		}
		mtime, _ := strconv.ParseInt(q.Get("mtime"), 10, 64)
		p, same, err := st.AddOver(dir, q.Get("name"), q.Get("over"), mtime, r.ContentLength, sess(r).who, r.Body)
		if err != nil {
			reply(w, err)
			return
		}
		writeJSON(w, map[string]any{"path": p, "same": same})
	})
	// 送る前に、同じ名前があるかと、空き容量を確かめる。
	mux.HandleFunc("POST /api/clash", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Dir   string
			Names []string
		}
		st := n.needStore(w)
		if st == nil || !decode(w, r, &in) {
			return
		}
		out := make([]*Found, len(in.Names))
		for i, name := range in.Names {
			out[i] = st.Clash(in.Dir, name)
		}
		writeJSON(w, map[string]any{"items": out, "free": freeSpace(st.dir)})
	})
	mux.HandleFunc("POST /api/lang", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Lang string }
		if !decode(w, r, &in) {
			return
		}
		err := n.setLang(sess(r), in.Lang)
		n.changed()
		reply(w, err)
	})
	mux.HandleFunc("POST /api/toured", func(w http.ResponseWriter, r *http.Request) {
		err := n.setToured(sess(r))
		n.changed()
		reply(w, err)
	})
	mux.HandleFunc("POST /api/folders", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Paths []string }
		st := n.needStore(w)
		if st == nil || !decode(w, r, &in) {
			return
		}
		for _, p := range in.Paths {
			if err := st.Ensure(portableName(p), sess(r).who); err != nil {
				reply(w, err)
				return
			}
		}
		reply(w, nil)
	})
	mux.HandleFunc("POST /api/mkdir", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Path string }
		if st := n.needStore(w); st != nil && decode(w, r, &in) {
			reply(w, st.Mkdir(in.Path, sess(r).who))
		}
	})
	mux.HandleFunc("POST /api/newfile", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Path string }
		st := n.needStore(w)
		if st == nil || !decode(w, r, &in) {
			return
		}
		if e, ok := st.Get(in.Path); ok && !e.Deleted {
			reply(w, errExists)
			return
		}
		dir, name := path.Split(in.Path)
		p, err := st.Add(strings.TrimSuffix(dir, "/"), name, nowMs(), 0, sess(r).who, strings.NewReader(""))
		if err != nil {
			reply(w, err)
			return
		}
		writeJSON(w, map[string]string{"path": p})
	})
	mux.HandleFunc("POST /api/text", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Path, Base, Text string }
		st := n.needStore(w)
		if st == nil || !decode(w, r, &in) {
			return
		}
		h, err := st.Write(in.Path, in.Base, []byte(in.Text), sess(r).who)
		if errors.Is(err, errStale) {
			fail(w, http.StatusPreconditionFailed, err.Error())
			return
		}
		if err != nil {
			reply(w, err)
			return
		}
		writeJSON(w, map[string]string{"hash": h})
	})
	mux.HandleFunc("POST /api/move", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Items []struct{ From, To, On string }
		}
		st := n.needStore(w)
		if st == nil || !decode(w, r, &in) {
			return
		}
		// 1 件が失敗しても残りは進め、できた分とできなかった分を返す。
		type moved struct{ From, To string }
		done, failed := []moved{}, []string{}
		var first error
		for _, it := range in.Items {
			to, err := st.MoveOver(it.From, it.To, it.On, sess(r).who)
			if err != nil {
				failed = append(failed, it.From)
				if first == nil {
					first = err
				}
				continue
			}
			done = append(done, moved{it.From, to})
		}
		if first != nil && len(done) == 0 {
			reply(w, first)
			return
		}
		out := map[string]any{"done": done, "failed": failed}
		if first != nil {
			out["error"] = plain(first).Error()
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/delete", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Paths []string }
		if st := n.needStore(w); st != nil && decode(w, r, &in) {
			reply(w, st.Delete(in.Paths, sess(r).who))
		}
	})
	mux.HandleFunc("POST /api/restore", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Paths []string }
		st := n.needStore(w)
		if st == nil || !decode(w, r, &in) {
			return
		}
		var first error
		for _, p := range in.Paths {
			err := st.Restore(p, sess(r).who, func(h string) (io.ReadCloser, error) { return n.openAny(r.Context(), h) })
			if err != nil && first == nil {
				first = fmt.Errorf("「%s」を復元できません。%w", path.Base(p), plain(err))
			}
		}
		reply(w, first)
	})
	mux.HandleFunc("POST /api/purge", func(w http.ResponseWriter, r *http.Request) {
		if st := n.needStore(w); st != nil {
			st.Purge(sess(r).who)
			reply(w, nil)
		}
	})
	mux.HandleFunc("GET /api/file", n.serveFile)
	mux.HandleFunc("GET /api/thumb", n.serveThumb)
	mux.HandleFunc("GET /api/preview", n.servePreview)

	tickets := map[string]zipTicket{}
	var tmu sync.Mutex
	mux.HandleFunc("POST /api/zip", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Paths []string }
		st := n.needStore(w)
		if st == nil || !decode(w, r, &in) {
			return
		}
		list := st.under(in.Paths)
		if len(list) == 0 {
			reply(w, errNotFound)
			return
		}
		id := randID(16)
		tmu.Lock()
		for k, t := range tickets {
			if time.Now().After(t.until) {
				delete(tickets, k)
			}
		}
		tickets[id] = zipTicket{list, time.Now().Add(5 * time.Minute)}
		tmu.Unlock()
		writeJSON(w, map[string]string{"url": "/api/zip?t=" + id})
	})
	mux.HandleFunc("GET /api/zip", func(w http.ResponseWriter, r *http.Request) {
		tmu.Lock()
		t, ok := tickets[r.FormValue("t")]
		tmu.Unlock()
		if ps := r.URL.Query()["p"]; len(ps) > 0 {
			if st := n.getStore(); st != nil {
				t = zipTicket{st.under(ps), time.Now().Add(time.Minute)}
				ok = len(t.entries) > 0
			}
		}
		if !ok || time.Now().After(t.until) {
			http.NotFound(w, r)
			return
		}
		defer n.busy()()
		name := "LocalDesk-" + time.Now().Format("20060102-150405") + ".zip"
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", attachment(name))
		z := zip.NewWriter(w)
		for _, e := range t.entries {
			if e.Dir {
				// 空のフォルダも、そのまま残す。
				z.CreateHeader(&zip.FileHeader{Name: e.Path + "/", Modified: time.UnixMilli(e.AddedAt)})
				continue
			}
			rc, err := n.openAny(r.Context(), e.Hash)
			if err != nil {
				// 欠けたまま「成功」に見せないよう、接続ごと切って失敗させる。
				panic(http.ErrAbortHandler)
			}
			// 写真と動画は縮まないので、圧縮せずに速さを取る。
			f, err := z.CreateHeader(&zip.FileHeader{Name: e.Path, Method: zip.Store, Modified: time.UnixMilli(e.Mtime)})
			if err == nil {
				_, err = io.Copy(f, rc)
			}
			rc.Close()
			if err != nil {
				panic(http.ErrAbortHandler)
			}
		}
		z.Close()
	})
}

func (n *Node) clientActive(id string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	c := n.cfg.Clients[id]
	return c != nil && !c.Revoked
}

func attachment(name string) string {
	return "attachment; filename*=UTF-8''" + strings.ReplaceAll(url.QueryEscape(name), "+", "%20")
}

func (n *Node) serveFile(w http.ResponseWriter, r *http.Request) {
	st := n.needStore(w)
	if st == nil {
		return
	}
	e, ok := st.Get(r.FormValue("path"))
	if !ok || e.Deleted || e.Dir {
		http.NotFound(w, r)
		return
	}
	ct, inline := shown(path.Ext(e.Path))
	if !inline || r.FormValue("dl") == "1" {
		w.Header().Set("Content-Disposition", attachment(path.Base(e.Path)))
	}
	if !inline {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", `"`+e.Hash+`"`)
	if f, err := st.Open(e.Hash); err == nil {
		defer f.Close()
		http.ServeContent(w, r, "", time.Time{}, f)
		return
	}
	ps := n.holders(e.Hash)
	if len(ps) == 0 {
		w.Header().Del("Content-Disposition")
		fail(w, http.StatusNotFound, "このファイルがある PC はオフラインです")
		return
	}
	n.relay(w, r, ps[0], "/peer/blob", "hash="+e.Hash)
}

// relay は、手元に無い中身を、持っている PC からそのまま流す。
func (n *Node) relay(w http.ResponseWriter, r *http.Request, p Peer, pth, query string) {
	defer n.busy()()
	c, secret := n.peerHTTP()
	rp := &httputil.ReverseProxy{
		Transport: c.Transport,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL = &url.URL{Scheme: "https", Host: p.Addr, Path: pth, RawQuery: query}
			pr.Out.Host = hostName
			rng := pr.In.Header.Get("Range")
			pr.Out.Header = http.Header{"X-LocalDesk-Key": {secret}}
			if rng != "" {
				pr.Out.Header.Set("Range", rng)
			}
		},
		ModifyResponse: func(res *http.Response) error {
			for _, h := range []string{"Content-Type", "Content-Security-Policy", "X-Content-Type-Options", "Referrer-Policy", "Cache-Control"} {
				res.Header.Del(h)
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusBadGateway) },
	}
	rp.ServeHTTP(w, r)
}

func (n *Node) ownerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/invite", func(w http.ResponseWriter, r *http.Request) {
		addrs := lanAddrs()
		if len(addrs) == 0 && n.opt.Bind == "" {
			fail(w, http.StatusConflict, "Wi-Fi に接続されていません")
			return
		}
		ip := "127.0.0.1"
		if len(addrs) > 0 {
			ip = addrs[0].ip.String()
		}
		n.mu.Lock()
		noHTTP := n.httpPort == ""
		n.mu.Unlock()
		if noHTTP {
			fail(w, http.StatusConflict, "案内のページを表示できません。LocalDesk を再起動してください")
			return
		}
		code, until := n.newInvite()
		u := n.lanURL("http", ip) + "/setup"
		svg, err := qrSVG(u)
		if err != nil {
			reply(w, err)
			return
		}
		writeJSON(w, map[string]any{"code": code, "until": until.UnixMilli(), "url": u, "qr": svg, "name": n.lanURL("https", hostName)})
	})
	mux.HandleFunc("GET /api/address", func(w http.ResponseWriter, r *http.Request) {
		out := []string{}
		for _, a := range lanAddrs() {
			out = append(out, strings.TrimPrefix(n.lanURL("https", a.ip.String()), "https://"))
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/check-folder", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Path string }
		if !decode(w, r, &in) {
			return
		}
		p := expandHome(in.Path)
		n.mu.Lock()
		old := n.cfg.Workspace
		n.mu.Unlock()
		if p == old {
			writeJSON(w, map[string]any{"path": p, "same": true})
			return
		}
		if err := checkWorkspace(p, old); err != nil {
			reply(w, err)
			return
		}
		_, err := os.Stat(filepath.Join(p, metaDir))
		writeJSON(w, map[string]any{"path": p, "files": countFiles(p), "used": err == nil})
	})
	mux.HandleFunc("POST /api/settings", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name      string
			Workspace string
			AutoCopy  *bool
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Workspace != "" {
			if err := n.setWorkspace(expandHome(in.Workspace)); err != nil {
				reply(w, err)
				return
			}
		}
		n.mu.Lock()
		if strings.TrimSpace(in.Name) != "" {
			n.cfg.Name = cleanName(in.Name)
			me := n.selfLocked()
			n.me.Store(&me)
		}
		if in.AutoCopy != nil {
			n.cfg.AutoCopy = *in.AutoCopy
		}
		err := n.save()
		ready := n.cfg.Workspace != ""
		n.mu.Unlock()
		if ready {
			n.startLAN()
		}
		n.changed()
		reply(w, err)
	})
	mux.HandleFunc("POST /api/rebuild-folder", func(w http.ResponseWriter, r *http.Request) {
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.problem != "missing" {
			reply(w, errors.New("フォルダはすでに使えます"))
			return
		}
		if err := os.MkdirAll(n.cfg.Workspace, 0o755); err != nil {
			reply(w, err)
			return
		}
		if err := n.openWorkspace(n.cfg.Workspace); err != nil {
			reply(w, err)
			return
		}
		n.changed()
		reply(w, nil)
	})
	mux.HandleFunc("POST /api/pick-folder", func(w http.ResponseWriter, r *http.Request) {
		p, err := pickFolder(word(r, "pick"))
		if err != nil {
			reply(w, err)
			return
		}
		writeJSON(w, map[string]string{"path": p})
	})
	n.clipRoutes(mux)
	mux.HandleFunc("POST /api/reveal", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Path string }
		st := n.needStore(w)
		if st == nil || !decode(w, r, &in) {
			return
		}
		full := st.dir
		if in.Path != "" {
			e, ok := st.Get(in.Path)
			if !ok || e.Deleted || e.Local == nil {
				reply(w, errors.New("この PC にはまだ同期されていません"))
				return
			}
			full = filepath.Join(st.dir, filepath.FromSlash(e.Path))
		}
		reply(w, reveal(full, in.Path != ""))
	})
	mux.HandleFunc("POST /api/open", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Path string }
		st := n.needStore(w)
		if st == nil || !decode(w, r, &in) {
			return
		}
		e, ok := st.Get(in.Path)
		switch {
		case !ok || e.Deleted || e.Dir || !e.have():
			reply(w, errors.New("この PC にはまだ同期されていません"))
		case !openable[strings.ToLower(path.Ext(e.Path))]:
			reply(w, errors.New("この種類のファイルは、フォルダから開いてください"))
		default:
			reply(w, reveal(filepath.Join(st.dir, filepath.FromSlash(e.Path)), false))
		}
	})
	mux.HandleFunc("POST /api/devices/remove", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID string }
		if !decode(w, r, &in) {
			return
		}
		n.mu.Lock()
		for id, c := range n.cfg.Clients {
			if id == in.ID || c.Main == in.ID {
				n.editClient(id, func(c *Client) { c.Revoked = true })
			}
		}
		if n.cfg.Peers[in.ID] != nil {
			delete(n.cfg.Peers, in.ID)
			delete(n.peers, in.ID)
		}
		err := n.save()
		n.mu.Unlock()
		n.changed()
		reply(w, err)
	})
	mux.HandleFunc("POST /api/devices/rename", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID, Name string }
		if !decode(w, r, &in) {
			return
		}
		name := strings.TrimSpace(in.Name)
		if name == "" {
			reply(w, errors.New("名前を入力してください"))
			return
		}
		if rs := []rune(cleanName(name)); len(rs) > 30 {
			name = string(rs[:30])
		} else {
			name = string(rs)
		}
		n.mu.Lock()
		if n.cfg.Clients[in.ID] == nil {
			n.mu.Unlock()
			reply(w, errNotFound)
			return
		}
		for id, c := range n.cfg.Clients {
			if id == in.ID || c.Main == in.ID {
				n.editClient(id, func(c *Client) { c.Name = name })
			}
		}
		err := n.save()
		n.mu.Unlock()
		n.changed()
		reply(w, err)
	})
	mux.HandleFunc("POST /api/pair/search", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		n.search(ctx)
		reply(w, nil)
	})
	mux.HandleFunc("POST /api/pair/start", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Addr string }
		if decode(w, r, &in) {
			reply(w, n.startPair(strings.TrimSpace(in.Addr)))
		}
	})
	mux.HandleFunc("POST /api/pair/answer", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Side string
			OK   bool
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Side == "in" {
			n.answerPair(in.OK)
		} else {
			n.confirmPair(in.OK)
		}
		reply(w, nil)
	})
	mux.HandleFunc("POST /api/group/leave", func(w http.ResponseWriter, r *http.Request) { reply(w, n.leaveGroup()) })
	mux.HandleFunc("GET /api/defaults", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"workspace": defaultWorkspace(), "name": n.self().Name})
	})
}

func expandHome(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if h, err := os.UserHomeDir(); err == nil {
			p = h + p[1:]
		}
	}
	if p == "" {
		return p
	}
	return filepath.Clean(p)
}
