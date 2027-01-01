package server

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"localdesk/internal/store"
)

// Desk にいる PC の登録は、どの PC でも同じになるように、1 件ずつ版の番号を付けて配り合う。
// 番号の大きい方が勝つので、どの順で届いても、全員に届けば同じ一覧になる。
// 外した登録も、外したという記録（Gone）を残して配る。残さないと、まだ知らない PC から戻ってきてしまう。
// 自分の登録は自分が正しい。ほかの PC が違うことを言っていたら、より新しい番号を付けて言い直す。

// key は、どの PC でも同じになるべき中身を返す。アドレスは PC ごとに見え方が違うので含めない。
func (p *Peer) key() string {
	b, _ := json.Marshal([]any{p.Gone, p.Name, p.Kind, p.AutoCopy, p.Machine, p.Next})
	return string(b)
}

func (p *Peer) newerThan(o *Peer) bool {
	if p.Ver != o.Ver {
		return p.Ver > o.Ver
	}
	return p.key() > o.key()
}

// 以下の関数は、tell を除き、n.mu を持った状態で呼ぶ。

func (n *Node) selfPeer() *Peer {
	return &Peer{ID: n.cfg.ID, Name: n.cfg.Name, Kind: kindOfPC(), AutoCopy: n.cfg.AutoCopy, Machine: n.opt.Machine, Ver: n.cfg.Ver}
}

func (n *Node) touchSelf() { n.cfg.Ver = max(store.NowMs(), n.cfg.Ver+1) }

func (n *Node) member(id string) *Peer {
	if p := n.cfg.Peers[id]; p != nil {
		return p
	}
	return n.cfg.Gone[id]
}

func (n *Node) setMember(p *Peer) {
	if p.Gone {
		delete(n.cfg.Peers, p.ID)
		delete(n.peers, p.ID)
		n.cfg.Gone[p.ID] = p
		return
	}
	delete(n.cfg.Gone, p.ID)
	delete(n.found, p.ID)
	n.cfg.Peers[p.ID] = p
}

func (n *Node) editMember(id string, f func(*Peer)) {
	p := *n.member(id)
	f(&p)
	p.Ver = max(store.NowMs(), p.Ver+1)
	n.setMember(&p)
}

// admit は、番号を確かめた相手を登録する。くわしい中身は、相手が自分で知らせてくる。
func (n *Node) admit(p *Peer) {
	o := n.member(p.ID)
	if o != nil && !o.Gone {
		o.Addr = p.Addr
		return
	}
	if o != nil {
		p.Ver = o.Ver + 1
	}
	n.setMember(p)
}

func (n *Node) memberList() []*Peer {
	out := []*Peer{n.selfPeer()}
	for _, m := range []map[string]*Peer{n.cfg.Peers, n.cfg.Gone} {
		for _, p := range m {
			c := *p
			out = append(out, &c)
		}
	}
	return out
}

// mergeMembers は、ほかの PC が持つ登録を取り込む。
// outdated は、相手がこの PC を外したと思っていることを表す。
func (n *Node) mergeMembers(in []*Peer) (diff, outdated bool) {
	for _, p := range in[:min(len(in), 1000)] {
		if p == nil || p.ID == "" || len(p.ID) > 40 || len(p.Name) > 200 {
			continue
		}
		if p.ID == n.cfg.ID {
			if p.key() != n.selfPeer().key() && p.Ver >= n.cfg.Ver {
				n.cfg.Ver = p.Ver + 1
				diff = true
			}
			outdated = outdated || p.Gone
			continue
		}
		o := n.member(p.ID)
		if o != nil && !p.newerThan(o) {
			continue
		}
		c := *p
		if o != nil && o.Addr != "" {
			c.Addr = o.Addr
		}
		n.setMember(&c)
		diff = true
	}
	return diff, outdated
}

// upLocked は、この PC か、いま話せている PC から見て、id の PC が動いているかを返す。
func (n *Node) upLocked(id string) bool {
	if n.aliveLocked(id) {
		return true
	}
	for p := range n.cfg.Peers {
		if n.aliveLocked(p) && slices.Contains(n.peers[p].around, id) {
			return true
		}
	}
	return false
}

// around は、この PC が直接話せている PC と、そこにつながっている端末を返す。
// 人づてに聞いたものは含めない。含めると、止まった PC がいつまでも動いていることになる。
func (n *Node) around() []string {
	var out []string
	for id := range n.cfg.Peers {
		if n.aliveLocked(id) {
			out = append(append(out, id), n.peers[id].online...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// forgetOld は、id の PC がアプリを入れ直す前に使っていた登録を外し、外したかを返す。
// いま動いているものは、目印が同じでも別に使われているので外さない。
func (n *Node) forgetOld(id, machine string) bool {
	if machine == "" {
		return false
	}
	now := n.cfg.Peers[id]
	gone := false
	for old, p := range maps.Clone(n.cfg.Peers) {
		same := p.Machine == machine
		if p.Machine == "" && now != nil {
			// 1.3.0 までの登録には目印が無いので、名前、種類、アドレスがすべて同じなら同じ PC とみなす。
			// 違っていても、その PC が起動すれば自分で登録を戻す。
			same = p.Name == now.Name && p.Kind == now.Kind && hostOf(p.Addr) != "" && hostOf(p.Addr) == hostOf(now.Addr)
		}
		if old != id && same && !n.upLocked(old) {
			n.editMember(old, func(p *Peer) { p.Gone, p.Next = true, id })
			gone = true
		}
	}
	return gone
}

func hostOf(addr string) string {
	h, _, _ := net.SplitHostPort(addr)
	return h
}

// heir は、外した登録を引き継いだ PC を返す。入れ直す前に追加したファイルも、いまの PC のものとして見せる。
func (n *Node) heir(p *Peer) *Peer {
	q := p
	for range 20 {
		if q.Next == n.cfg.ID {
			return n.selfPeer()
		}
		if q = n.member(q.Next); q == nil {
			return p
		}
		if !q.Gone {
			return q
		}
	}
	return p
}

func byNameAndID(a, b *Peer) int { return strings.Compare(a.Name+"\x00"+a.ID, b.Name+"\x00"+b.ID) }

// setFrom は、ほかの PC への通信に、鍵と、こちらへ返事をするための番号を付ける。
func setFrom(r *http.Request, secret, id, port string) {
	r.Header.Set("X-LocalDesk-Key", secret)
	r.Header.Set("X-LocalDesk-From", id)
	r.Header.Set("X-LocalDesk-Port", port)
}

// heardFrom は、声を掛けてきた PC のアドレスを覚える。
// アドレスが変わった PC を、自動検出が届かない Wi-Fi でも、片方だけがオフラインと出したままにしないため。
func (n *Node) heardFrom(r *http.Request) {
	id, port := r.Header.Get("X-LocalDesk-From"), r.Header.Get("X-LocalDesk-Port")
	if k, err := strconv.Atoi(port); err != nil || k < 1 || k > 65535 {
		return
	}
	addr := net.JoinHostPort(remoteIP(r), port)
	n.mu.Lock()
	defer n.mu.Unlock()
	if p := n.member(id); p != nil && p.Addr != addr && !n.aliveLocked(id) {
		p.Addr = addr
		n.save()
	}
}

// tell は、登録をこちらから知らせる。外された PC には誰も聞きに来ないので、自分で伝える。
// Desk を退出したあとにも使うので、通信の口と鍵は呼ぶ側が渡す。
func tell(c *http.Client, secret, port string, to []Peer, me *Peer) {
	b, _ := json.Marshal([]*Peer{me})
	for _, p := range to {
		go func() {
			req, err := http.NewRequest("POST", "https://"+p.Addr+"/peer/members", bytes.NewReader(b))
			if err != nil {
				return
			}
			setFrom(req, secret, me.ID, port)
			if r, err := c.Do(req); err == nil {
				r.Body.Close()
			}
		}()
	}
}

func (n *Node) tellSelf(to ...Peer) {
	c, secret := n.peerHTTP()
	n.mu.Lock()
	me, port := n.selfPeer(), n.httpsPort
	n.mu.Unlock()
	tell(c, secret, port, to, me)
}

func (n *Node) heardMembers(w http.ResponseWriter, r *http.Request) {
	var in []*Peer
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	n.mu.Lock()
	diff, _ := n.mergeMembers(in)
	if diff {
		n.save()
	}
	n.mu.Unlock()
	if diff {
		n.changed()
	}
	w.WriteHeader(http.StatusNoContent)
}

// pulledMembers は、同期の返事に入っていた登録を取り込み、変わったかを返す。
func (n *Node) pulledMembers(p Peer, rep *indexReply) (diff, outdated bool) {
	if n.cfg.Peers[p.ID] == nil {
		return false, false // 返事を待つ間に外した。
	}
	if rep.Members != nil {
		diff, outdated = n.mergeMembers(rep.Members)
	} else {
		// 1.3.1 までの PC は、起動中の PC だけを番号なしで知らせてくる。
		for _, o := range rep.Peers {
			if o.ID != "" && o.ID != n.cfg.ID && n.member(o.ID) == nil && (o.Machine == "" || o.Machine != n.opt.Machine) {
				n.setMember(&Peer{ID: o.ID, Name: o.Name, Kind: o.Kind, Addr: o.Addr, AutoCopy: o.AutoCopy, Machine: o.Machine})
				diff = true
			}
		}
		now := Peer{Name: rep.Name, Kind: rep.Kind, AutoCopy: rep.AutoCopy, Machine: rep.Machine}
		if c := n.cfg.Peers[p.ID]; c.key() != now.key() {
			n.editMember(p.ID, func(c *Peer) { c.Name, c.Kind, c.AutoCopy, c.Machine = now.Name, now.Kind, now.AutoCopy, now.Machine })
			diff = true
		}
	}
	// 自動検出が届かない Wi-Fi でも、ほかの PC が話せているアドレスを教われば同期できる。
	for _, o := range rep.Peers {
		if c := n.cfg.Peers[o.ID]; c != nil && o.Addr != "" && c.Addr != o.Addr && !n.aliveLocked(o.ID) {
			c.Addr, diff = o.Addr, true
		}
	}
	if c := n.cfg.Peers[p.ID]; c != nil {
		diff = n.forgetOld(c.ID, c.Machine) || diff
	}
	diff = n.forgetOld(n.cfg.ID, n.opt.Machine) || diff
	return diff, outdated
}
