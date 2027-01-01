package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"localdesk/internal/cert"
	"localdesk/internal/platform"
	"localdesk/internal/store"
)

type indexReply struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Kind     string        `json:"kind"`
	AutoCopy bool          `json:"autoCopy"`
	Machine  string        `json:"machine,omitempty"`
	Started  int64         `json:"started"`
	Epoch    string        `json:"epoch"`
	Seq      int64         `json:"seq"`
	Entries  []store.Entry `json:"entries"`
	Clients  []*Client     `json:"clients"`
	Online   []string      `json:"online"`
	Peers    []Peer        `json:"peers"`
}

// stay は、ほかの場所への転送を断る。鍵を付けた通信を、知らない相手へ送らないため。
func stay(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// peerHTTP は、同じ共有フォルダの PC だけを相手にする通信の口を返す。
func (n *Node) peerHTTP() (*http.Client, string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	t := &http.Transport{
		// アドレスは Wi-Fi ごとに変わるので、証明書は共有フォルダの名前で確かめる。
		TLSClientConfig:       &tls.Config{RootCAs: n.cfg.Group.Pool(), ServerName: cert.HostName, MinVersion: tls.VersionTLS13},
		DialContext:           (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
		ResponseHeaderTimeout: 20 * time.Second,
		DisableKeepAlives:     true,
	}
	return &http.Client{Transport: t, CheckRedirect: stay}, n.cfg.Group.Secret
}

func (n *Node) peerDo(ctx context.Context, p Peer, method, path string, body any, hdr http.Header) (*http.Response, error) {
	c, secret := n.peerHTTP()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://"+p.Addr+path, r)
	if err != nil {
		return nil, err
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	req.Header.Set("X-LocalDesk-Key", secret)
	req.Header.Set("X-LocalDesk-From", n.self().ID)
	return c.Do(req)
}

func (n *Node) peerList(aliveOnly bool) []Peer {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []Peer
	for id, p := range n.cfg.Peers {
		if p.Addr != "" && (!aliveOnly || n.aliveLocked(id)) {
			out = append(out, *p)
		}
	}
	return out
}

// forgetOld は、id の PC がアプリを入れ直す前に使っていた登録を外し、外したかを返す。n.mu を持った状態で呼ぶ。
// いま動いているものは、目印が同じでも別に使われているので外さない。
func (n *Node) forgetOld(id, machine string) bool {
	gone := false
	for old, p := range n.cfg.Peers {
		if machine != "" && old != id && p.Machine == machine && !n.aliveLocked(old) {
			delete(n.cfg.Peers, old)
			delete(n.peers, old)
			gone = true
		}
	}
	return gone
}

func (n *Node) syncLoop() {
	t := time.NewTicker(n.opt.Tick)
	defer t.Stop()
	round := 0
	for {
		poked := false
		select {
		case <-n.quit:
			return
		case <-n.poke:
			poked = true
			time.Sleep(80 * time.Millisecond)
		case <-t.C:
			round++
		}
		// 自動検出が効かない Wi-Fi のために、見えていない PC にも前回のアドレスでときどき声を掛ける。
		for _, p := range n.peerList(round%5 != 0 || poked) {
			if poked {
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					if r, err := n.peerDo(ctx, p, "POST", "/peer/poke", nil, nil); err == nil {
						r.Body.Close()
					}
				}()
			}
			if !poked {
				// 応答しない PC があっても、ほかの PC との同期を待たせない。
				go n.pullIdle(p)
			}
		}
	}
}

func (n *Node) pullState(id string) *peerState {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.peerLocked(id)
}

// pullIdle は、前の取り込みがまだ終わっていなければ何もしない。
func (n *Node) pullIdle(p Peer) {
	if ps := n.pullState(p.ID); ps.pulling.TryLock() {
		defer ps.pulling.Unlock()
		n.pullLocked(p, ps)
	}
}

func (n *Node) pull(p Peer) {
	ps := n.pullState(p.ID)
	ps.pulling.Lock()
	defer ps.pulling.Unlock()
	n.pullLocked(p, ps)
}

func (n *Node) pullLocked(p Peer, ps *peerState) {
	st := n.getStore()
	if st == nil {
		return
	}
	n.mu.Lock()
	epoch, seq, was := ps.epoch, ps.seq, n.aliveLocked(p.ID)
	n.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var rep indexReply
	err := func() error {
		r, err := n.peerDo(ctx, p, "GET", fmt.Sprintf("/peer/index?epoch=%s&since=%d", url.QueryEscape(epoch), seq), nil, nil)
		if err != nil {
			return err
		}
		defer r.Body.Close()
		if r.StatusCode != 200 {
			return fmt.Errorf("応答 %d", r.StatusCode)
		}
		return json.NewDecoder(r.Body).Decode(&rep)
	}()
	if err == nil && rep.ID != p.ID {
		err = errors.New("別の PC が応答しました")
	}
	if err != nil {
		n.mu.Lock()
		ps.failed = err.Error()
		n.mu.Unlock()
		return
	}
	n.mergeClients(rep.Clients)
	merged := st.Merge(rep.Entries)

	n.mu.Lock()
	ps.failed = ""
	ps.lastSeen = time.Now()
	ps.started = rep.Started
	if rep.Epoch != ps.epoch {
		ps.avail = map[string]string{}
	}
	for _, e := range rep.Entries {
		if e.Avail() {
			ps.avail[store.Key(e.Path)] = e.Hash
		} else {
			delete(ps.avail, store.Key(e.Path))
		}
	}
	if merged {
		ps.epoch, ps.seq = rep.Epoch, rep.Seq
	}
	diff := !was || len(rep.Entries) > 0 || fmt.Sprint(ps.online) != fmt.Sprint(rep.Online)
	ps.online = rep.Online
	// 自動検出が届かない Wi-Fi でも、直接つないでいない PC と同期できるようにする。
	for _, o := range rep.Peers {
		if o.Machine != "" && o.Machine == n.opt.Machine {
			continue // この PC が入れ直す前の登録。ほかの PC には、しばらく起動中に見えている。
		}
		if o.ID != "" && o.ID != n.cfg.ID && n.cfg.Peers[o.ID] == nil && n.cfg.Peers[p.ID] != nil {
			n.cfg.Peers[o.ID] = &o
			delete(n.found, o.ID)
			n.save()
			diff = true
		}
	}
	if c := n.cfg.Peers[p.ID]; c != nil && (c.Name != rep.Name || c.AutoCopy != rep.AutoCopy || c.Kind != rep.Kind || c.Machine != rep.Machine) {
		c.Name, c.AutoCopy, c.Kind, c.Machine = rep.Name, rep.AutoCopy, rep.Kind, rep.Machine
		n.save()
		diff = true
	}
	if n.forgetOld(rep.ID, rep.Machine) {
		n.save()
		diff = true
	}
	n.mu.Unlock()
	if diff {
		n.hub.notify()
	}
}

func (n *Node) fetchLoop() {
	t := time.NewTicker(n.opt.Tick / 2)
	defer t.Stop()
	for {
		select {
		case <-n.quit:
			return
		case <-t.C:
		}
		st := n.getStore()
		if st == nil {
			continue
		}
		n.mu.Lock()
		all := n.cfg.AutoCopy
		n.mu.Unlock()
		want := st.Wanted(all)
		full := 0
		for i, e := range want {
			if n.getStore() != st {
				break
			}
			if !n.canRetry(e.Hash) {
				if n.tooBig(st, e) {
					full++
				}
				continue
			}
			err := error(nil)
			if n.tooBig(st, e) {
				full++
				err = errFull
			} else {
				err = n.fetchOne(st, e, len(want)-i)
			}
			if err != nil && !errors.Is(err, store.ErrNotFound) && !errors.Is(err, store.ErrLocalFirst) {
				log.Printf("%s を取り込めません: %v", e.Path, err)
				n.failed(e.Hash)
			} else if err == nil {
				n.mu.Lock()
				delete(n.retry, e.Hash)
				n.mu.Unlock()
			}
		}
		n.mu.Lock()
		had := n.xfer != nil || n.full != full
		n.xfer, n.full = nil, full
		n.mu.Unlock()
		if had {
			n.hub.notify()
		}
	}
}

// tooBig は、空き容量が足りずに置けないかを返す。ほかのアプリの分を残すため、少し余裕を見る。
func (n *Node) tooBig(st *store.Store, e store.Entry) bool {
	free := platform.FreeSpace(st.Dir)
	return !e.Dir && free >= 0 && e.Size+200<<20 > free && e.Size > 1<<20
}

func (n *Node) canRetry(hash string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	r := n.retry[hash]
	return r == nil || time.Now().After(r.until)
}

// failed は、次に試すまでの間を延ばす。大きいファイルを何度も受け取り直さないため。
func (n *Node) failed(hash string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	r := n.retry[hash]
	if r == nil {
		r = &retry{}
		n.retry[hash] = r
	}
	r.tries++
	r.until = time.Now().Add(min(5*time.Minute, n.opt.Tick<<min(r.tries, 10)))
}

func (n *Node) fetchOne(st *store.Store, e store.Entry, left int) error {
	if e.Dir {
		return st.Place(e, nil)
	}
	if f, err := st.Open(e.Hash); err == nil {
		defer f.Close()
		return st.Place(e, f)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stalled := time.AfterFunc(30*time.Second, cancel)
	defer stalled.Stop()
	rc, from, err := n.openRemote(ctx, e.Hash)
	if err != nil {
		return err
	}
	defer rc.Close()
	defer n.busy()()
	n.mu.Lock()
	n.xfer = &transfer{Path: e.Path, From: from, Total: e.Size, Left: left}
	n.mu.Unlock()
	n.hub.notify()
	last := time.Now()
	return st.Place(e, readerFunc(func(b []byte) (int, error) {
		m, err := rc.Read(b)
		stalled.Reset(30 * time.Second)
		n.mu.Lock()
		if n.xfer != nil {
			n.xfer.Done += int64(m)
		}
		n.mu.Unlock()
		if time.Since(last) > 500*time.Millisecond {
			last = time.Now()
			n.hub.notify()
		}
		return m, err
	}))
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(b []byte) (int, error) { return f(b) }

// holders は、その中身を今すぐ渡せる PC を返す。
func (n *Node) holders(hash string) []Peer {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []Peer
	for id, ps := range n.peers {
		p := n.cfg.Peers[id]
		if p == nil || !n.aliveLocked(id) {
			continue
		}
		for _, h := range ps.avail {
			if h == hash {
				out = append(out, *p)
				break
			}
		}
	}
	return out
}

func (n *Node) openRemote(ctx context.Context, hash string) (io.ReadCloser, string, error) {
	for _, p := range n.holders(hash) {
		r, err := n.peerDo(ctx, p, "GET", "/peer/blob?hash="+hash, nil, nil)
		if err != nil {
			continue
		}
		if r.StatusCode == 200 {
			return r.Body, p.Name, nil
		}
		r.Body.Close()
	}
	return nil, "", store.ErrNotFound
}

// openAny は、手元に無ければほかの PC から取り寄せて開く。
func (n *Node) openAny(ctx context.Context, hash string) (io.ReadCloser, error) {
	if st := n.getStore(); st != nil {
		if f, err := st.Open(hash); err == nil {
			return f, nil
		}
	}
	rc, _, err := n.openRemote(ctx, hash)
	return rc, err
}

func (n *Node) peerRoutes(mux *http.ServeMux) {
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			n.mu.Lock()
			secret := n.cfg.Group.Secret
			n.mu.Unlock()
			if !sameSecret(r.Header.Get("X-LocalDesk-Key"), secret) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /peer/index", auth(func(w http.ResponseWriter, r *http.Request) {
		st := n.getStore()
		if st == nil {
			http.Error(w, "LocalDesk を開けません", http.StatusServiceUnavailable)
			return
		}
		since, _ := strconv.ParseInt(r.FormValue("since"), 10, 64)
		if r.FormValue("epoch") != n.epoch {
			since = 0
		}
		rep := indexReply{Epoch: n.epoch, Started: n.started, Clients: n.clientList(), Online: n.hub.online()}
		rep.Entries, rep.Seq = st.Since(since)
		// 起動中の PC だけを教える。一覧から外した PC を、ほかの PC が復活させないため。
		rep.Peers = n.peerList(true)
		n.mu.Lock()
		rep.ID, rep.Name, rep.Kind, rep.AutoCopy = n.cfg.ID, n.cfg.Name, kindOfPC(), n.cfg.AutoCopy
		rep.Machine = n.opt.Machine
		n.mu.Unlock()
		writeJSON(w, rep)
	}))
	mux.HandleFunc("POST /peer/poke", auth(func(w http.ResponseWriter, r *http.Request) {
		from := r.Header.Get("X-LocalDesk-From")
		for _, p := range n.peerList(false) {
			if p.ID == from {
				go n.pull(p)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("GET /peer/blob", auth(func(w http.ResponseWriter, r *http.Request) {
		st := n.getStore()
		if st == nil {
			http.NotFound(w, r)
			return
		}
		f, err := st.Open(r.FormValue("hash"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		defer n.busy()()
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, "", time.Time{}, f)
	}))
	mux.HandleFunc("GET /peer/preview", auth(n.peerPreview))
	mux.HandleFunc("GET /peer/thumb", auth(func(w http.ResponseWriter, r *http.Request) {
		p, err := n.localThumb(r.FormValue("hash"), r.FormValue("ext"), r.FormValue("s") == "l")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		b, err := os.ReadFile(p)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(b)
	}))
	mux.HandleFunc("POST /peer/code", auth(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Code string }
		json.NewDecoder(io.LimitReader(r.Body, 1000)).Decode(&in)
		writeJSON(w, map[string]string{"result": n.useInvite(in.Code)})
	}))
}
