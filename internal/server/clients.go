package server

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"localdesk/internal/ids"
	"localdesk/internal/store"
)

// iPhone の Safari と Chrome は Cookie を共有しないので、それぞれが別の登録になる。
// Wi-Fi の中で同じ機器だと分かったものは、古い方の登録（Main）にまとめて 1 台として見せる。
// 機器の番号は偽れるので、表示をまとめるためだけに使い、入る許可の代わりにはしない。

// seenKey は、機器の番号と IP アドレスの組を表す。
// 中継器は配下の機器を同じ番号に見せることがあるので、IP アドレスも合わせて見る。
func (n *Node) seenKey(ip string) string {
	mac := n.opt.MAC(ip)
	if mac == "" {
		return ""
	}
	return tokenHash(mac + "|" + ip)[:24]
}

// noteSeen は、登録済みの端末がどの機器から来たかを記録し、同じ機器の登録をまとめる。
func (n *Node) noteSeen(id, ip string) {
	n.mu.Lock()
	if n.seenIP[id] == ip {
		n.mu.Unlock()
		return
	}
	n.seenIP[id] = ip
	n.mu.Unlock()
	k := n.seenKey(ip)
	if k == "" {
		return
	}
	n.mu.Lock()
	c := n.cfg.Clients[id]
	if c == nil || c.Revoked || c.Seen == k {
		n.mu.Unlock()
		return
	}
	n.editClient(id, func(c *Client) { c.Seen = k })
	n.unify(k, c.Name, c.Kind)
	n.save()
	n.mu.Unlock()
	n.changed()
}

// editClient は、n.mu を持った状態で呼ぶ。
func (n *Node) editClient(id string, f func(*Client)) {
	c := *n.cfg.Clients[id]
	f(&c)
	c.Ver = max(store.NowMs(), c.Ver+1)
	n.cfg.Clients[id] = &c
}

// unify は、同じ機器で名前と種類も同じ登録を、いちばん古い登録にまとめ、まとめたかを返す。n.mu を持った状態で呼ぶ。
func (n *Node) unify(seen, name, kind string) bool {
	var same []*Client
	for _, c := range n.cfg.Clients {
		if !c.Revoked && c.Main == "" && c.Seen == seen && c.Name == name && c.Kind == kind {
			same = append(same, c)
		}
	}
	if len(same) < 2 {
		return false
	}
	slices.SortFunc(same, func(a, b *Client) int {
		if a.AddedAt != b.AddedAt {
			return int(a.AddedAt - b.AddedAt)
		}
		return strings.Compare(a.ID, b.ID)
	})
	for _, c := range same[1:] {
		for id, o := range n.cfg.Clients {
			if id == c.ID || o.Main == c.ID {
				n.editClient(id, func(x *Client) { x.Main = same[0].ID })
			}
		}
	}
	return true
}

// mainOf は、まとめた先の登録を返す。n.mu を持った状態で呼ぶ。
func (n *Node) mainOf(c *Client) *Client {
	for range 8 {
		m := n.cfg.Clients[c.Main]
		if c.Main == "" || m == nil {
			break
		}
		c = m
	}
	return c
}

// joinHint は、登録の画面に初めから入れておく名前を返す。
// iOS は端末名をブラウザーにも Wi-Fi にも公開しないので、登録済みならその名前を、初めてなら機種の名前を使う。
func (n *Node) joinHint(w http.ResponseWriter, r *http.Request) {
	label := map[string]string{"iphone": "iPhone", "ipad": "iPad", "android": "Android", "mac": "Mac", "windows": "Windows"}[r.FormValue("kind")]
	if label == "" {
		label = "デバイス"
	}
	k := n.seenKey(remoteIP(r))
	n.mu.Lock()
	defer n.mu.Unlock()
	used := map[string]bool{}
	for _, c := range n.cfg.Clients {
		if c.Revoked || c.Main != "" {
			continue
		}
		if k != "" && c.Seen == k && c.Kind == r.FormValue("kind") {
			writeJSON(w, map[string]any{"name": c.Name, "known": true})
			return
		}
		used[c.Name] = true
	}
	name := label
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("%s %d", label, i)
	}
	writeJSON(w, map[string]any{"name": name, "known": false})
}

func tokenHash(t string) string {
	s := sha256.Sum256([]byte(t))
	return hex.EncodeToString(s[:])
}

// clientByToken は、登録と、それをまとめた先の登録を返す。
func (n *Node) clientByToken(tok string) (own, main *Client) {
	if tok == "" {
		return nil, nil
	}
	h := tokenHash(tok)
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, c := range n.cfg.Clients {
		if m := n.mainOf(c); !c.Revoked && !m.Revoked && c.TokenHash == h {
			a, b := *c, *m
			return &a, &b
		}
	}
	return nil, nil
}

func (n *Node) addClient(name, kind string) (Client, string, error) {
	tok := ids.New(32)
	c := &Client{ID: ids.New(8), Name: name, Kind: kind, TokenHash: tokenHash(tok), AddedAt: store.NowMs(), Ver: store.NowMs()}
	n.mu.Lock()
	n.cfg.Clients[c.ID] = c
	err := n.save()
	n.mu.Unlock()
	n.changed()
	return *c, tok, err
}

// joinClient は、同じ端末の 2 つの記録を 1 つにする。どちらの PC で行っても同じ結果になる。
// 別の PC で名前などが後から変わっても、登録の解除とまとめた先は消さない。
func joinClient(a, b *Client) *Client {
	text := func(c *Client) string { t, _ := json.Marshal(c); return string(t) }
	if b.Ver > a.Ver || (b.Ver == a.Ver && text(b) > text(a)) {
		a, b = b, a
	}
	c := *a
	c.Revoked = a.Revoked || b.Revoked
	if c.Main == "" {
		c.Main = b.Main
	}
	if c != *a {
		c.Ver++ // 1.3.1 までの PC は版が上がった記録しか取り込まないので、足したことが届くように上げる。
	}
	return &c
}

func (n *Node) mergeClients(in []*Client) {
	n.mu.Lock()
	diff := false
	for _, c := range in {
		if c == nil || c.ID == "" {
			continue
		}
		if o := n.cfg.Clients[c.ID]; o != nil {
			if c = joinClient(c, o); *c == *o {
				continue
			}
		}
		n.cfg.Clients[c.ID] = c
		diff = true
	}
	// 同じ機器が別々の PC で登録していたら、両方の記録がそろったここでまとめる。
	for _, c := range in {
		if c == nil || n.cfg.Clients[c.ID] == nil {
			continue
		}
		if c = n.cfg.Clients[c.ID]; c.Seen != "" && !c.Revoked && c.Main == "" {
			diff = n.unify(c.Seen, c.Name, c.Kind) || diff
		}
	}
	if diff {
		n.save()
	}
	n.mu.Unlock()
	if diff {
		n.hub.notify()
	}
}

func (n *Node) clientList() []*Client {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := slices.Collect(maps.Values(n.cfg.Clients))
	for i, c := range out {
		cp := *c
		out[i] = &cp
	}
	slices.SortFunc(out, func(a, b *Client) int { return cmp.Or(cmp.Compare(a.AddedAt, b.AddedAt), strings.Compare(a.ID, b.ID)) })
	return out
}
