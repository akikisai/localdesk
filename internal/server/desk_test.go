package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"localdesk/internal/store"
)

type deskState struct {
	Tour    bool
	Linked  bool
	Devices []struct {
		Name             string
		PC, Self, Online bool
	}
	PairIn  *struct{ Give bool }
	PairOut *struct {
		State, Msg string
		Give       bool
	}
}

func (p *pc) desk() (s deskState) {
	p.t.Helper()
	_, b := p.do("GET", "/api/state", nil)
	if err := json.Unmarshal(b, &s); err != nil {
		p.t.Fatal(err)
	}
	return s
}

func addPhone(p *pc, id string) {
	p.mu.Lock()
	p.cfg.Clients[id] = &Client{ID: id, Name: id, Kind: "iphone", Ver: 1}
	p.save()
	p.mu.Unlock()
}

// 使い方の案内は、端末ごとに 1 回だけ自分から出る。
func TestTourOncePerDevice(t *testing.T) {
	t.Parallel()
	a := startPC(t, "Mac-1")
	addPhone(a, "c1")
	a.mu.Lock()
	a.cfg.Clients["c2"] = &Client{ID: "c2", Name: "iPhone", Kind: "iphone", Main: "c1"}
	a.cfg.Clients["c3"] = &Client{ID: "c3", Name: "iPad", Kind: "ipad"}
	a.mu.Unlock()
	tour := func(id string) bool { return a.state(session{who: store.Origin{ID: id}})["tour"].(bool) }
	if !a.desk().Tour || !tour("c1") || !tour("c2") || !tour("c3") || tour("知らない端末") {
		t.Fatal("初めは全端末に出し、登録の無い端末には出さない")
	}
	a.post("/api/toured", map[string]any{}, 200)
	if a.desk().Tour || !tour("c1") {
		t.Fatal("PC で見終えても、iPhone の分は残る")
	}
	// Safari と Chrome のように同じ機器の登録は、片方で見れば足りる。
	if err := a.setToured(session{who: store.Origin{ID: "c2"}}); err != nil {
		t.Fatal(err)
	}
	if tour("c1") || tour("c2") || !tour("c3") {
		t.Fatal("同じ機器の登録だけが見終えた扱いになる")
	}
	var c Config
	b, _ := os.ReadFile(filepath.Join(a.opt.Home, "config.json"))
	if json.Unmarshal(b, &c) != nil || !c.Toured || !c.Clients["c1"].Toured || c.Clients["c3"].Toured {
		t.Fatal("保存されていない")
	}
	if c.Clients["c1"].Ver < 2 {
		t.Fatal("ほかの PC に伝わる版になっていない")
	}
}

// 仲間がいない 2 台では頼んだ側が参加し、仲間がいる側から頼むと相手を招待する。
func TestJoinOrInvite(t *testing.T) {
	t.Parallel()
	for _, v := range []struct {
		name        string
		host, guest bool
		give        bool
	}{{"2 台とも初めて", false, false, false}, {"相手の Desk に仲間がいる", true, false, false}, {"自分の Desk に仲間がいる", false, true, true}} {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			host, guest := startPC(t, "Mac-1"), startPC(t, "Windows")
			if v.host {
				addPhone(host, "スマホ")
			}
			if v.guest {
				addPhone(guest, "スマホ")
			}
			if host.desk().Linked != v.host || guest.desk().Linked != v.guest {
				t.Fatal("仲間の有無が画面に伝わらない")
			}
			host.write("同じ.txt", "Mac の中身")
			host.write("Mac だけ.txt", "1")
			guest.write("同じ.txt", "Windows の中身")
			guest.write("仕事/Windows だけ.txt", "2")
			took := func(p *pc, n int) bool {
				return len(p.getStore().Snapshot()) >= n
			}
			eventually(t, "取り込み", func() bool { return took(host, 2) && took(guest, 3) })

			guest.post("/api/pair/start", map[string]string{"Addr": "127.0.0.1:" + host.httpsPort}, 200)
			if in, out := host.desk().PairIn, guest.desk().PairOut; in == nil || out == nil || in.Give != v.give || out.Give != v.give {
				t.Fatal("参加か招待かが、両方の画面でそろわない", in, out)
			}
			guest.post("/api/pair/answer", map[string]any{"Side": "out", "OK": true}, 200)
			host.post("/api/pair/answer", map[string]any{"Side": "in", "OK": true}, 200)
			eventually(t, "登録", func() bool { return guest.desk().PairOut.State == "done" })
			// つながった直後から、相手がオンラインと出る。
			online := false
			for _, d := range guest.desk().Devices {
				online = online || d.PC && !d.Self && d.Online
			}
			if !online {
				t.Fatal("つながったのにオフラインと出る")
			}
			eventually(t, "両方の中身がそろう", func() bool { return host.files() == guest.files() && strings.Count(host.files(), "|") == 3 })
			for _, w := range []string{"Mac の中身", "Windows の中身", "Mac だけ.txt=1", "仕事/Windows だけ.txt=2"} {
				if !strings.Contains(host.files(), w) {
					t.Fatalf("%s が失われた: %s", w, host.files())
				}
			}
			for _, p := range []*pc{host, guest} {
				p.mu.Lock()
				n := len(p.cfg.Clients)
				p.mu.Unlock()
				if (v.host || v.guest) && n != 1 {
					t.Fatal("iPhone の登録が引き継がれない", p.cfg.Name, n)
				}
			}
		})
	}
}

// 両方に仲間がいるときは理由を返し、片方が抜ければ参加できる。
func TestJoinAfterLeaving(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "Mac-1"), startPC(t, "Mac-2")
	addPhone(a, "A のスマホ")
	addPhone(b, "B のスマホ")
	b.write("残る.txt", "1")
	out := b.post("/api/pair/start", map[string]string{"Addr": "127.0.0.1:" + a.httpsPort}, 409)
	if !strings.Contains(string(out), "Desk から退出") {
		t.Fatal(string(out))
	}
	b.post("/api/group/leave", map[string]any{}, 200)
	if b.desk().Linked || b.read("残る.txt") != "1" {
		t.Fatal("抜けても、ファイルは残る")
	}
	// 断られた申し込みが残っている間は、相手が混み合っていると返すことがある。
	a.mu.Lock()
	a.pairIn = nil
	a.mu.Unlock()
	pair(t, a, b)
	same(t, "参加", "残る.txt=1", a, b)
}

// 番号が違うと答えたら、どちらの Desk も変わらない。
func TestJoinDeclined(t *testing.T) {
	t.Parallel()
	a, b := startPC(t, "Mac-1"), startPC(t, "Mac-2")
	a.write("A.txt", "1")
	group := func(p *pc) string {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.cfg.Group.ID
	}
	ga, gb := group(a), group(b)
	b.post("/api/pair/start", map[string]string{"Addr": "127.0.0.1:" + a.httpsPort}, 200)
	b.post("/api/pair/answer", map[string]any{"Side": "out", "OK": true}, 200)
	a.post("/api/pair/answer", map[string]any{"Side": "in", "OK": false}, 200)
	eventually(t, "断られた知らせ", func() bool { s := b.desk().PairOut; return s != nil && s.State == "failed" })
	time.Sleep(300 * time.Millisecond)
	a.mu.Lock()
	b.mu.Lock()
	defer a.mu.Unlock()
	defer b.mu.Unlock()
	if len(a.cfg.Peers)+len(b.cfg.Peers) != 0 || a.cfg.Group.ID != ga || b.cfg.Group.ID != gb || b.read("A.txt") != "<なし>" {
		t.Fatal("断ったのに、つながっている")
	}
}

// 同じ Desk にいる PC は、画面で 1 つにまとめられるよう、同じ Desk の目印を付けて返す。
func TestFoundTellsDesk(t *testing.T) {
	t.Parallel()
	a, b, c, d := startPC(t, "Mac-1"), startPC(t, "Mac-2"), startPC(t, "Mac-3"), startPC(t, "Mac-4")
	pair(t, a, b)
	for _, p := range []*pc{a, b, d} {
		c.look(context.Background(), c.pairClient(), "127.0.0.1", p.httpsPort)
	}
	_, s := c.do("GET", "/api/state", nil)
	var st struct{ Found []struct{ Name, Desk string } }
	if err := json.Unmarshal(s, &st); err != nil {
		t.Fatal(err)
	}
	desk := map[string]string{}
	for _, f := range st.Found {
		desk[f.Name] = f.Desk
	}
	if len(desk) != 3 || desk["Mac-1"] == "" || desk["Mac-1"] != desk["Mac-2"] || desk["Mac-1"] == desk["Mac-4"] {
		t.Fatal("Desk の目印が正しくない", desk)
	}
}

// アプリを入れ直した PC が参加し直したら、どの PC でも前の登録と置き換わる。
func TestReinstalledPCReplacesOld(t *testing.T) {
	t.Parallel()
	start := func(name, machine string) *pc {
		return startPCOpt(t, name, func(o *Options) { o.Machine = machine })
	}
	a, c, old := start("Mac-1", "m1"), start("Mac-2", "m2"), start("Win", "w")
	pair(t, a, c)
	pair(t, a, old)
	list := func(p *pc) string {
		p.mu.Lock()
		defer p.mu.Unlock()
		var l []string
		for id, q := range p.cfg.Peers {
			l = append(l, id+q.Machine)
		}
		slices.Sort(l)
		return strings.Join(l, " ")
	}
	want := func(ps ...*pc) string {
		var l []string
		for _, p := range ps {
			l = append(l, p.cfg.ID+p.opt.Machine)
		}
		slices.Sort(l)
		return strings.Join(l, " ")
	}
	eventually(t, "3 台がそろう", func() bool { return list(a) == want(c, old) && list(c) == want(a, old) && list(old) == want(a, c) })

	// 同じ目印でも、どちらも動いている間は外さない。
	twin := start("Win", "w")
	pair(t, a, twin)
	eventually(t, "両方が残る", func() bool {
		return list(a) == want(c, old, twin) && list(c) == want(a, old, twin) && list(twin) == want(a, c)
	})

	old.Stop()
	for _, p := range []*pc{a, c, twin} {
		p.mu.Lock()
		p.peerLocked(old.cfg.ID).lastSeen = time.Time{}
		p.mu.Unlock()
	}
	eventually(t, "前の登録が消える", func() bool { return list(a) == want(c, twin) && list(c) == want(a, twin) && list(twin) == want(a, c) })
}

// 参加し直した PC は、受け取った一覧にある自分の前の登録を載せない。
func TestBundleSkipsOwnOld(t *testing.T) {
	t.Parallel()
	a := startPCOpt(t, "Win", func(o *Options) { o.Machine = "w" })
	a.mu.Lock()
	defer a.mu.Unlock()
	a.applyBundle(&pairBundle{Group: a.cfg.Group, Peers: []*Peer{{ID: "host", Machine: "m"}, {ID: "old", Machine: "w"}, {ID: "v130"}}})
	if len(a.cfg.Peers) != 2 || a.cfg.Peers["old"] != nil {
		t.Fatal(a.cfg.Peers)
	}
}
