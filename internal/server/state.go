package server

import (
	"errors"
	"maps"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"localdesk/internal/names"
	"localdesk/internal/store"
)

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
	Path    string       `json:"path"`
	Fix     string       `json:"fix,omitempty"`
	Dir     bool         `json:"dir,omitempty"`
	Size    int64        `json:"size"`
	Mtime   int64        `json:"mtime"`
	Hash    string       `json:"hash,omitempty"`
	Origin  store.Origin `json:"origin"`
	AddedAt int64        `json:"addedAt"`
	On      []string     `json:"on"`
	Ready   bool         `json:"ready"`

	DeletedAt int64         `json:"deletedAt,omitempty"`
	DeletedBy *store.Origin `json:"deletedBy,omitempty"`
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
	"memo": {"メモ", "Note", "笔记"},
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
	var entries []store.Entry
	if st != nil {
		entries = st.Snapshot()
	}
	clients := n.clientList()
	online := n.hub.online()

	n.mu.Lock()
	defer n.mu.Unlock()
	self := n.selfLocked()
	devs := []deviceView{}
	known := map[string]store.Origin{}
	peers := slices.SortedFunc(maps.Values(n.cfg.Peers), byNameAndID)
	// 並びと色がどの PC でも同じになるよう、この PC も決まった順の中に置く。
	for _, p := range slices.SortedFunc(slices.Values(append(slices.Clone(peers), n.selfPeer())), byNameAndID) {
		me := p.ID == self.ID
		devs = append(devs, deviceView{p.ID, p.Name, p.Kind, true, me, me || n.upLocked(p.ID), p.AutoCopy})
		known[p.ID] = store.Origin{ID: p.ID, Name: p.Name, Kind: p.Kind}
		if n.aliveLocked(p.ID) {
			online = append(append(online, n.peers[p.ID].online...), n.peers[p.ID].around...)
		}
	}
	for _, p := range n.cfg.Gone {
		h := n.heir(p)
		known[p.ID] = store.Origin{ID: h.ID, Name: h.Name, Kind: h.Kind}
	}
	for _, c := range clients {
		m := n.mainOf(c)
		known[c.ID] = store.Origin{ID: m.ID, Name: m.Name, Kind: m.Kind}
		if !c.Revoked && c.Main == "" {
			devs = append(devs, deviceView{c.ID, c.Name, c.Kind, false, false, slices.Contains(online, c.ID), false})
		}
	}
	fresh := func(o store.Origin) store.Origin {
		if v, ok := known[o.ID]; ok {
			return v
		}
		return o
	}
	files, trash := []fileView{}, []fileView{}
	win := slices.ContainsFunc(devs, func(d deviceView) bool { return d.PC && d.Kind == "windows" })
	limit := time.Now().Add(-store.TrashKeep).UnixMilli()
	for _, e := range entries {
		if e.Deleted && (e.Dir || e.Purged || e.DeletedAt < limit) {
			continue
		}
		v := fileView{Path: e.Path, Dir: e.Dir, Size: e.Size, Mtime: e.Mtime, Hash: e.Hash, Origin: fresh(e.Origin), AddedAt: e.AddedAt, On: []string{}}
		if e.Avail() {
			v.On, v.Ready = append(v.On, self.ID), true
		}
		for _, p := range peers {
			if ps := n.peers[p.ID]; ps != nil && !e.Dir {
				if h, ok := ps.avail[store.Key(e.Path)]; ok && h == e.Hash {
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
		if name := path.Base(e.Path); win && names.Clean(name) != name {
			v.Fix = names.Clean(name)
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
		"devices": devs, "files": files, "trash": trash, "transfer": moving, "full": n.full, "lanError": n.lanErr, "version": n.opt.Version,
	}
	if s.local {
		out["workspace"] = n.cfg.Workspace
		out["update"], out["autoUpdate"] = n.up.View(), !n.cfg.ManualUpdate
		out["linked"] = n.members() > 0
		found := []map[string]string{}
		for id, b := range n.found {
			if time.Since(b.seen) < b.keep {
				found = append(found, map[string]string{"id": id, "name": b.Name, "kind": b.Kind, "addr": b.addr, "desk": b.Group})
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
