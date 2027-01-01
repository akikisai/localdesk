package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"localdesk/internal/cert"
	"localdesk/internal/names"
	"localdesk/internal/platform"
	"localdesk/internal/qr"
	"localdesk/internal/store"
)

func (n *Node) ownerRoutes(mux *http.ServeMux) {
	n.updateRoutes(mux)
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
		svg, err := qr.SVG(u)
		if err != nil {
			reply(w, err)
			return
		}
		writeJSON(w, map[string]any{"code": code, "until": until.UnixMilli(), "url": u, "qr": svg, "name": n.lanURL("https", cert.HostName)})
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
		_, err := os.Stat(filepath.Join(p, store.MetaDir))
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
		was := n.selfPeer().key()
		if strings.TrimSpace(in.Name) != "" {
			n.cfg.Name = names.Clean(in.Name)
			me := n.selfLocked()
			n.me.Store(&me)
		}
		if in.AutoCopy != nil {
			n.cfg.AutoCopy = *in.AutoCopy
		}
		if n.selfPeer().key() != was {
			n.touchSelf()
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
		p, err := platform.PickFolder(word(r, "pick"))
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
		full := st.Dir
		if in.Path != "" {
			e, ok := st.Get(in.Path)
			if !ok || e.Deleted || e.Local == nil {
				reply(w, errors.New("この PC にはまだ同期されていません"))
				return
			}
			full = filepath.Join(st.Dir, filepath.FromSlash(e.Path))
		}
		reply(w, platform.Reveal(full, in.Path != ""))
	})
	mux.HandleFunc("POST /api/open", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Path string }
		st := n.needStore(w)
		if st == nil || !decode(w, r, &in) {
			return
		}
		e, ok := st.Get(in.Path)
		switch {
		case !ok || e.Deleted || e.Dir || !e.Have():
			reply(w, errors.New("この PC にはまだ同期されていません"))
		case !openable[strings.ToLower(path.Ext(e.Path))]:
			reply(w, errors.New("この種類のファイルは、フォルダから開いてください"))
		default:
			reply(w, platform.Reveal(filepath.Join(st.Dir, filepath.FromSlash(e.Path)), false))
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
			n.editMember(in.ID, func(p *Peer) { p.Gone = true })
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
		if rs := []rune(names.Clean(name)); len(rs) > 30 {
			name = string(rs[:30])
		} else {
			name = string(rs)
		}
		n.mu.Lock()
		if n.cfg.Clients[in.ID] == nil {
			n.mu.Unlock()
			reply(w, store.ErrNotFound)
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
