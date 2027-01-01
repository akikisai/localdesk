package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"path"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"localdesk/internal/cert"
	"localdesk/internal/names"
	"localdesk/internal/store"
	"localdesk/web"
)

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
	who   store.Origin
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
		s := session{who: store.Origin{ID: cl.ID, Name: cl.Name, Kind: cl.Kind}}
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
		ok := ip != nil && cert.IsLAN(ip)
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
		writeJSON(w, map[string]string{"name": n.lanURL("https", cert.HostName), "ip": n.lanURL("https", host)})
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
		w.Write(g.Profile())
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
	})
	return secure(lanOnly(mux))
}

func serveWeb(w http.ResponseWriter, r *http.Request, name string) {
	b, err := web.Files.ReadFile(name)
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
		fail(w, http.StatusForbidden, "確認コードが一致しません")
		return
	default:
		fail(w, http.StatusForbidden, "確認コードの有効期限が切れています。PC の「デバイスを追加」で新しい確認コードを発行してください")
		return
	}
	name := names.Clean(in.Name)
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

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "入力を読めませんでした")
		return false
	}
	return true
}

func (n *Node) needStore(w http.ResponseWriter) *store.Store {
	st := n.getStore()
	if st == nil {
		fail(w, http.StatusServiceUnavailable, store.ErrGone.Error())
	}
	return st
}

func reply(w http.ResponseWriter, err error) {
	if err != nil {
		code := http.StatusConflict
		if errors.Is(err, store.ErrNotFound) {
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
