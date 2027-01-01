package server

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"localdesk/internal/cert"
	"localdesk/internal/ids"
	"localdesk/internal/media"
	"localdesk/internal/names"
	"localdesk/internal/platform"
	"localdesk/internal/store"
)

// openable は、画面から既定のアプリで開いてよい種類を表す。
// ほかの端末から届いたプログラムを、確かめずに実行してしまわないよう、書類と画像などに限る。
var openable = func() map[string]bool {
	m := map[string]bool{}
	for _, e := range strings.Fields(".txt .md .csv .log .json .pdf .jpg .jpeg .png .gif .webp .heic .heif .avif .bmp .mp4 .m4v .mov .webm .mp3 .m4a .wav .aac .docx .xlsx .pptx .pages .numbers .key") {
		m[e] = true
	}
	return m
}()

type zipTicket struct {
	entries []store.Entry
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
		dir := names.Compose(q.Get("dir"))
		if dir != "" {
			dir = names.Portable(dir)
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
		out := make([]*store.Found, len(in.Names))
		for i, name := range in.Names {
			out[i] = st.Clash(in.Dir, name)
		}
		writeJSON(w, map[string]any{"items": out, "free": platform.FreeSpace(st.Dir)})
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
			if err := st.Ensure(names.Portable(p), sess(r).who); err != nil {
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
			reply(w, store.ErrExists)
			return
		}
		dir, name := path.Split(in.Path)
		p, err := st.Add(strings.TrimSuffix(dir, "/"), name, store.NowMs(), 0, sess(r).who, strings.NewReader(""))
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
		if errors.Is(err, store.ErrStale) {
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
		list := st.Under(in.Paths)
		if len(list) == 0 {
			reply(w, store.ErrNotFound)
			return
		}
		id := ids.New(16)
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
				t = zipTicket{st.Under(ps), time.Now().Add(time.Minute)}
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
	ct, inline := media.Type(path.Ext(e.Path))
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
			pr.Out.Host = cert.HostName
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
