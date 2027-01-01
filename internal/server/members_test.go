package server

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"localdesk/internal/store"
)

// devices は、画面に出るデバイスの一覧を、出る順のまま返す。「このデバイス」かどうかは画面ごとに違うので外す。
func (p *pc) devices() []string {
	var out []string
	for _, d := range p.state(session{local: true})["devices"].([]deviceView) {
		out = append(out, fmt.Sprintf("%s %s %s pc=%v online=%v copy=%v", d.ID, d.Name, d.Kind, d.PC, d.Online, d.AutoCopy))
	}
	return out
}

func (p *pc) deviceNames() string {
	var out []string
	for _, d := range p.state(session{local: true})["devices"].([]deviceView) {
		s := d.Name
		if !d.Online {
			s += "(切)"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// agree は、どの PC の画面でも、デバイスの一覧が want のとおりで、並びも状態もまったく同じになるまで待つ。
func agree(t *testing.T, what, want string, ps ...*pc) {
	t.Helper()
	var since time.Time
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		good := true
		for _, p := range ps {
			good = good && p.deviceNames() == want && slices.Equal(p.devices(), ps[0].devices())
		}
		if !good {
			since = time.Time{}
		} else if since.IsZero() {
			since = time.Now()
		} else if time.Since(since) > 400*time.Millisecond { // いったんそろっても、戻ってしまわないことを見る。
			return
		}
		if time.Now().After(end) {
			for _, p := range ps {
				t.Logf("%s の画面:\n  %s", p.cfg.Name, strings.Join(p.devices(), "\n  "))
			}
			t.Fatalf("%s: 一覧が「%s」でそろわない", what, want)
		}
	}
}

// down は、p を止め、残りの PC から見えなくなったことにする。本来は 11 秒待つところを縮める。
func down(p *pc, rest ...*pc) {
	p.Stop()
	<-p.ended
	for _, q := range rest {
		q.mu.Lock()
		if ps := q.peers[p.cfg.ID]; ps != nil {
			ps.lastSeen = time.Time{}
		}
		q.mu.Unlock()
	}
}

func machinePC(t *testing.T, name, machine string) *pc {
	return startPCOpt(t, name, func(o *Options) { o.Machine = machine })
}

// 再起動した PC。設定と番号は同じまま使う。
func restart(t *testing.T, p *pc) *pc {
	t.Helper()
	opt := p.opt
	n, err := New(opt)
	if err != nil {
		t.Fatal(err)
	}
	if err := n.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.Stop(); <-n.ended })
	q := &pc{n, t, p.dir, p.c}
	r, err := q.c.Get(n.localURL + "/?k=" + n.cfg.LocalToken)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	return q
}

func removeDevice(p *pc, id string) { p.post("/api/devices/remove", map[string]string{"ID": id}, 200) }

// 参加、名前の変更、端末の追加と解除が、どの PC の一覧にも同じように出る。
func TestDevicesAgree(t *testing.T) {
	t.Parallel()
	a, b, c := startPC(t, "A"), startPC(t, "B"), startPC(t, "C")
	pair(t, a, b)
	agree(t, "2 台", "A B", a, b)
	pair(t, b, c)
	agree(t, "3 台", "A B C", a, b, c)
	b.post("/api/settings", map[string]any{"Name": "Z", "AutoCopy": false}, 200)
	agree(t, "名前の変更", "A C Z", a, b, c)
	ph, _, _ := c.addClient("iPhone", "iphone")
	a.addClient("iPad", "ipad")
	agree(t, "端末の追加", "A C Z iPhone(切) iPad(切)", a, b, c)
	a.post("/api/devices/rename", map[string]string{"ID": ph.ID, "Name": "電話"}, 200)
	agree(t, "端末の名前", "A C Z 電話(切) iPad(切)", a, b, c)
	removeDevice(b, ph.ID)
	agree(t, "端末の解除", "A C Z iPad(切)", a, b, c)
}

// 止まっている PC を 1 か所で解除すると、全員の一覧から消え、また起動すれば全員の一覧に戻る。
func TestRemovedPCEverywhere(t *testing.T) {
	t.Parallel()
	a, b, c := startPC(t, "A"), startPC(t, "B"), startPC(t, "C")
	pair(t, a, b)
	pair(t, a, c)
	agree(t, "3 台", "A B C", a, b, c)
	down(c, a, b)
	agree(t, "止めた", "A B C(切)", a, b)
	removeDevice(a, c.cfg.ID)
	agree(t, "解除した", "A B", a, b)
	a2 := restart(t, func() *pc { down(a, b); return a }())
	agree(t, "再起動しても戻らない", "A B", a2, b)
	// A は止まっていたので、C が知っている B から全員に伝わる。
	c2 := restart(t, c)
	agree(t, "起動すると戻る", "A B C", a2, b, c2)
}

// 解除したときに止まっていた PC も、起動すると同じ一覧になる。
func TestRemovalReachesSleepingPC(t *testing.T) {
	t.Parallel()
	a, b, c := startPC(t, "A"), startPC(t, "B"), startPC(t, "C")
	pair(t, a, b)
	pair(t, a, c)
	agree(t, "3 台", "A B C", a, b, c)
	down(c, a, b)
	agree(t, "止めた", "A B C(切)", a, b)
	down(b, a)
	removeDevice(a, c.cfg.ID)
	agree(t, "1 台だけが知っている", "A B(切)", a)
	b2 := restart(t, b)
	agree(t, "あとから起動した PC にも伝わる", "A B", a, b2)
}

// Desk を退出した PC は、残った全員の一覧から消え、入り直すと 1 台として戻る。
func TestLeaveEverywhere(t *testing.T) {
	t.Parallel()
	a, b, c := startPC(t, "A"), startPC(t, "B"), startPC(t, "C")
	pair(t, a, b)
	pair(t, a, c)
	agree(t, "3 台", "A B C", a, b, c)
	c.post("/api/group/leave", map[string]any{}, 200)
	agree(t, "退出した", "A B", a, b)
	agree(t, "退出した側", "C", c)
	pair(t, b, c)
	agree(t, "入り直した", "A B C", a, b, c)
}

// アプリを入れ直した PC は、全員の一覧で前の登録と置き換わり、前に追加したファイルも引き継ぐ。
func TestReinstalledPCReplacesOld(t *testing.T) {
	t.Parallel()
	a, c, old := machinePC(t, "A", "m1"), machinePC(t, "C", "m2"), machinePC(t, "Win", "w")
	pair(t, a, c)
	pair(t, a, old)
	agree(t, "3 台", "A C Win", a, c, old)
	old.put("", "x.txt", "1", "")
	same(t, "ファイル", "x.txt=1", a, c, old)
	old.Stop() // 止めた直後で、ほかの PC からはまだ動いて見えている。
	<-old.ended
	now := machinePC(t, "Win", "w")
	pair(t, a, now)
	agree(t, "入れ直した", "A C Win", a, c, now)
	for _, p := range []*pc{a, c, now} {
		eventually(t, "追加元が引き継がれる", func() bool {
			fs := p.state(session{local: true})["files"].([]fileView)
			return len(fs) == 1 && fs[0].Origin.ID == now.cfg.ID
		})
	}
}

// 目印が同じでも、どちらも動いているなら両方を残す。
func TestSameMachineBothRunning(t *testing.T) {
	t.Parallel()
	a, x, y := machinePC(t, "A", "m1"), machinePC(t, "W1", "w"), machinePC(t, "W2", "w")
	pair(t, a, x)
	pair(t, a, y)
	agree(t, "両方が残る", "A W1 W2", a, x, y)
}

// 1.3.1 までに残った古い登録は、PC ごとにばらばらでも、更新すれば全員の一覧から消える。
func TestOldGhostsAreCleaned(t *testing.T) {
	t.Parallel()
	a, b, w := machinePC(t, "A", "m1"), machinePC(t, "B", "m2"), machinePC(t, "Win", "w")
	pair(t, a, b)
	pair(t, a, w)
	agree(t, "3 台", "A B Win", a, b, w)
	ghost := func(p *pc, id, name, addr string) {
		p.mu.Lock()
		p.cfg.Peers[id] = &Peer{ID: id, Name: name, Kind: kindOfPC(), Addr: addr, AutoCopy: true}
		p.mu.Unlock()
	}
	ghost(a, "ghost1", "Win", "127.0.0.1:1")
	ghost(b, "ghost1", "Win", "127.0.0.1:1")
	ghost(b, "ghost2", "Win", "127.0.0.1:2")
	ghost(b, "zzzzzz", "Win", "127.0.0.9:2") // アドレスが違うので、別の PC かもしれない。
	agree(t, "片付いた", "A B Win Win(切)", a, b, w)
	removeDevice(w, "zzzzzz")
	agree(t, "残りは手で消せる", "A B Win", a, b, w)
}

// 直接話せない PC どうしでも、間の PC が話せていれば、一覧もオンラインの状態も同じになる。
func TestPartlyReachable(t *testing.T) {
	t.Parallel()
	a, b, c := startPC(t, "A"), startPC(t, "B"), startPC(t, "C")
	pair(t, a, b)
	pair(t, a, c)
	agree(t, "3 台", "A B C", a, b, c)
	stop := make(chan struct{})
	done := make(chan struct{})
	block := func(p, q *pc) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if x := p.cfg.Peers[q.cfg.ID]; x != nil {
			x.Addr = "127.0.0.1:1"
			p.peerLocked(q.cfg.ID).lastSeen = time.Time{}
		}
	}
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
				block(b, c)
				block(c, b)
			}
		}
	}()
	c.post("/api/settings", map[string]any{"Name": "C2"}, 200)
	agree(t, "B と C が話せない", "A B C2", a, b, c)
	close(stop)
	<-done
	eventually(t, "話せるようになったら、教わったアドレスでつながる", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.aliveLocked(c.cfg.ID)
	})
}

// iPhone の解除と名前の変更が別々の PC で重なっても、片方にだけ残らない。
func TestClientEditsConverge(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "A"), startPC(t, "B")
	pair(t, a, b)
	ph, _, _ := a.addClient("iPhone", "iphone")
	agree(t, "追加", "A B iPhone(切)", a, b)
	a.mu.Lock()
	b.mu.Lock()
	a.editClient(ph.ID, func(c *Client) { c.Revoked = true })
	b.editClient(ph.ID, func(c *Client) { c.Name = "電話"; c.Ver += 1000 }) // 解除を知らないまま、あとから変えた。
	b.mu.Unlock()
	a.mu.Unlock()
	agree(t, "解除が残る", "A B", a, b)
}

// Safari を A、Chrome を B で登録しても、同じ iPhone なら 1 台にまとまる。
func TestSamePhoneOnTwoPCs(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "A"), startPC(t, "B")
	pair(t, a, b)
	for _, p := range []*pc{a, b} {
		c, _, _ := p.addClient("iPhone", "iphone")
		p.mu.Lock()
		p.editClient(c.ID, func(c *Client) { c.Seen = "同じ機器" })
		p.mu.Unlock()
	}
	agree(t, "1 台にまとまる", "A B iPhone(切)", a, b)
}

// 無作為に参加、変更、解除、入れ直しを行い、無作為な順で知らせ合っても、最後は全員の一覧が同じになる。
// 通信をせず、届く順番だけを入れ替えて何千通りも試す。
func TestMembersConverge(t *testing.T) {
	t.Parallel()
	from, to := 0, 400
	// 種を増やして調べるとき用。例: LOCALDESK_SEEDS=1000,9000
	fmt.Sscanf(os.Getenv("LOCALDESK_SEEDS"), "%d,%d", &from, &to)
	for seed := from; seed < to; seed++ {
		r := rand.New(rand.NewPCG(uint64(seed), 11))
		var all, live []*Node
		add := func(machine string) *Node {
			n := &Node{opt: Options{Home: "/dev/null/保存しない", Machine: machine}, peers: map[string]*peerState{}, found: map[string]*beacon{}, hub: newHub(), poke: make(chan struct{}, 1)}
			n.cfg = Config{ID: fmt.Sprintf("n%02d", len(all)), Name: fmt.Sprintf("PC%d", r.IntN(3)), Peers: map[string]*Peer{}, Gone: map[string]*Peer{}, Clients: map[string]*Client{}}
			n.touchSelf()
			if len(live) > 0 { // 参加した相手から、一覧を受け取る。
				h := live[r.IntN(len(live))]
				n.mergeMembers(copyOf(h.memberList()))
				h.admit(&Peer{ID: n.cfg.ID, Name: n.cfg.Name, Addr: "192.168.0.9:443"})
				n.forgetOld(n.cfg.ID, machine)
			}
			all, live = append(all, n), append(live, n)
			return n
		}
		gossip := func(from, to *Node) {
			if from == to || to.member(from.cfg.ID) == nil && len(live) > 1 && r.IntN(4) > 0 {
				return
			}
			to.peerLocked(from.cfg.ID).lastSeen = time.Now()
			if _, outdated := to.mergeMembers(copyOf(from.memberList())); outdated {
				from.mergeMembers([]*Peer{to.selfPeer()}) // tellSelf にあたる。
			}
			to.forgetOld(from.cfg.ID, from.opt.Machine)
			to.mergeClients(copyClients(from.clientList()))
		}
		for i := range 3 {
			add(fmt.Sprint("m", i))
		}
		for range 60 {
			n := live[r.IntN(len(live))]
			switch r.IntN(9) {
			case 0:
				n.cfg.Name = fmt.Sprintf("PC%d", r.IntN(5))
				n.touchSelf()
			case 1: // 解除。動いている PC なら、あとで自分から戻ってくる。
				if l := n.memberList(); len(l) > 1 {
					if p := l[1+r.IntN(len(l)-1)]; !p.Gone {
						n.editMember(p.ID, func(p *Peer) { p.Gone = true })
					}
				}
			case 2: // 入れ直し。前の番号の PC は、もう動かない。
				if len(all) < 9 && len(live) > 1 {
					live = slices.DeleteFunc(live, func(x *Node) bool { return x == n })
					for _, x := range live {
						delete(x.peers, n.cfg.ID)
					}
					add(n.opt.Machine)
				}
			case 3:
				id := fmt.Sprintf("c%d", len(n.cfg.Clients))
				if n.cfg.Clients[id] == nil {
					n.cfg.Clients[id] = &Client{ID: id, Name: "iPhone", Kind: "iphone", AddedAt: int64(r.IntN(5)), Seen: fmt.Sprint("s", r.IntN(3)), Ver: store.NowMs()}
				}
			case 4, 5:
				if l := n.clientList(); len(l) > 0 {
					n.editClient(l[r.IntN(len(l))].ID, func(c *Client) {
						if r.IntN(2) == 0 {
							c.Revoked = true
						} else {
							c.Name = fmt.Sprint("電話", r.IntN(3))
						}
					})
				}
			default:
				gossip(live[r.IntN(len(live))], n)
			}
		}
		for range 12 {
			for _, i := range r.Perm(len(live) * len(live)) {
				from, to := live[i/len(live)], live[i%len(live)]
				if from != to {
					to.peerLocked(from.cfg.ID).lastSeen = time.Now()
					if _, outdated := to.mergeMembers(copyOf(from.memberList())); outdated {
						from.mergeMembers([]*Peer{to.selfPeer()})
					}
					to.forgetOld(from.cfg.ID, from.opt.Machine)
					to.mergeClients(copyClients(from.clientList()))
				}
			}
		}
		view := func(n *Node) string {
			var l []string
			for _, p := range n.memberList() {
				l = append(l, p.ID+p.key())
			}
			slices.Sort(l)
			c, _ := json.Marshal(n.clientList())
			return strings.Join(l, "\n") + "\n" + string(c)
		}
		for _, n := range live {
			if view(n) != view(live[0]) {
				t.Fatalf("種 %d: 一覧が違う\n%s\n---\n%s", seed, view(live[0]), view(n))
			}
			seen := map[string]string{}
			for _, p := range n.memberList() {
				if p.Gone {
					continue
				}
				if o := seen[p.Machine]; o != "" && p.Machine != "" {
					t.Fatalf("種 %d: 同じ機械が 2 つある %s %s", seed, o, p.ID)
				}
				seen[p.Machine] = p.ID
			}
			for _, x := range live {
				if x != n && n.cfg.Peers[x.cfg.ID] == nil {
					t.Fatalf("種 %d: 動いている %s が一覧に無い", seed, x.cfg.ID)
				}
			}
		}
	}
}

// 2 つの記録をまとめた結果は、どちらの順でも同じで、中身が変わったなら元のどちらよりも新しい。
// 1.3.1 までの PC は、版が上がった記録しか取り込まない。
func TestJoinClient(t *testing.T) {
	t.Parallel()
	off := &Client{ID: "a", Name: "iPhone", Ver: 5, Revoked: true}
	named := &Client{ID: "a", Name: "電話", Ver: 9, Main: ""}
	merged := &Client{ID: "a", Name: "iPhone", Ver: 7, Main: "b"}
	for _, c := range [][2]*Client{{off, named}, {off, merged}, {named, merged}} {
		x, y := joinClient(c[0], c[1]), joinClient(c[1], c[0])
		if *x != *y {
			t.Errorf("順番で変わる: %+v %+v", *x, *y)
		}
		if newest := max(c[0].Ver, c[1].Ver); x.Ver <= newest {
			t.Errorf("版が上がらない: %+v", *x)
		}
		if x.Revoked != (c[0].Revoked || c[1].Revoked) || x.Main != c[0].Main+c[1].Main {
			t.Errorf("解除かまとめた先が消えた: %+v", *x)
		}
		if again := joinClient(x, c[0]); *again != *x {
			t.Errorf("同じものを受け取って変わる: %+v", *again)
		}
	}
}

// 送るときと同じように、JSON にして渡す。
func copyOf(l []*Peer) (out []*Peer) {
	b, _ := json.Marshal(l)
	json.Unmarshal(b, &out)
	return out
}

func copyClients(l []*Client) (out []*Client) {
	b, _ := json.Marshal(l)
	json.Unmarshal(b, &out)
	return out
}
