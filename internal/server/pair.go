package server

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"localdesk/internal/cert"
	"localdesk/internal/ids"
	"localdesk/internal/names"
)

const (
	inviteFor = 10 * time.Minute
	pairFor   = 2 * time.Minute
)

func sameSecret(a, b string) bool {
	return b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// invite は、iPhone などのブラウザー端末を 1 台だけ参加させる番号を表す。
type invite struct {
	code  string
	until time.Time
	tries int
}

func (n *Node) newInvite() (string, time.Time) {
	v, _ := rand.Int(rand.Reader, big.NewInt(1000000))
	n.mu.Lock()
	defer n.mu.Unlock()
	n.invite = &invite{code: fmt.Sprintf("%06d", v), until: time.Now().Add(inviteFor)}
	return n.invite.code, n.invite.until
}

// useInvite は、番号が合えば使用済みにして ok を返す。
// 総当たりを防ぐため、5 回間違えた番号は無効にする。
func (n *Node) useInvite(code string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	v := n.invite
	if v == nil || time.Now().After(v.until) {
		n.invite = nil
		return "none"
	}
	if sameSecret(code, v.code) {
		n.invite = nil
		n.hub.notify()
		return "ok"
	}
	v.tries++
	if v.tries >= 5 {
		n.invite = nil
		n.hub.notify()
		return "none"
	}
	return "wrong"
}

// checkInvite は、番号を出している PC が別でも通るように、ほかの PC にも確かめる。
// localdesk.local を受け持つ PC と、番号を表示した PC が同じとは限らないため。
func (n *Node) checkInvite(code string) string {
	res := n.useInvite(code)
	if res == "ok" {
		return res
	}
	for _, p := range n.peerList(true) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		r, err := n.peerDo(ctx, p, "POST", "/peer/code", map[string]string{"Code": code}, nil)
		if err == nil {
			var out struct{ Result string }
			json.NewDecoder(io.LimitReader(r.Body, 1000)).Decode(&out)
			r.Body.Close()
			if out.Result == "ok" {
				cancel()
				return "ok"
			}
			if out.Result == "wrong" {
				res = "wrong"
			}
		}
		cancel()
	}
	return res
}

// PC どうしの登録では、互いの鍵から同じ 6 桁の番号を作り、両方の画面で人が見比べる。
// 先に約束の値（commit）を送るので、間に割り込んだ端末が番号を合わせることはできない。

type pairIn struct {
	sid       string
	id, name  string
	kind      string
	addr      string
	commit    []byte
	key       *ecdh.PrivateKey
	nonce     []byte
	code      string
	secret    []byte
	until     time.Time
	approved  bool
	declined  bool
	delivered bool
	give      bool // 相手の組にこの PC が移る
}

type pairOut struct {
	sid    string
	addr   string
	name   string
	code   string
	state  string // wait、ready、failed、done
	msg    string
	okHere bool
	bundle *pairBundle
	until  time.Time
	give   bool // この PC の組に相手を迎える
	hostID string
	kind   string
	secret []byte
}

type pairBundle struct {
	Group   cert.Group `json:"group"`
	Peers   []*Peer    `json:"peers"`
	Clients []*Client  `json:"clients"`
	Members []*Peer    `json:"members,omitempty"` // 1.3.1 までの PC は読まない

	CertGiven bool `json:"certGiven"`
}

type pairStart struct {
	ID, Name, Kind, Port string
	Commit               []byte
	Members              int
}

type pairStartReply struct {
	SID, ID, Name, Kind string
	Pub, Nonce          []byte
	Members             int
}

type pairReveal struct {
	SID        string
	Pub, Nonce []byte
}

// pairGive は、どちらの組に合わせるかを決める。ふつうは頼んだ側が相手の組に入るが、
// 頼んだ側だけに仲間がいるなら、その仲間が外れないように相手を迎える。
func pairGive(joiner, host int) bool { return joiner > 0 && host == 0 }

func pairCode(pubJ, pubH, nJ, nH []byte, give bool) string {
	h := sha256.New()
	h.Write([]byte("localdesk pair"))
	for _, b := range [][]byte{pubJ, pubH, nJ, nH} {
		h.Write(b)
	}
	fmt.Fprint(h, give)
	return fmt.Sprintf("%06d", binary.BigEndian.Uint64(h.Sum(nil))%1000000)
}

func pairSecret(priv *ecdh.PrivateKey, pub, nJ, nH []byte) ([]byte, error) {
	p, err := ecdh.X25519().NewPublicKey(pub)
	if err != nil {
		return nil, err
	}
	s, err := priv.ECDH(p)
	if err != nil {
		return nil, err
	}
	return hkdf.Key(sha256.New, s, append(append([]byte{}, nJ...), nH...), "localdesk pair bundle", 32)
}

func gcm(k []byte) cipher.AEAD {
	b, err := aes.NewCipher(k)
	if err != nil {
		panic(err)
	}
	g, err := cipher.NewGCM(b)
	if err != nil {
		panic(err)
	}
	return g
}

func (n *Node) pairRoutes(mux *http.ServeMux) {
	// 同じ Wi-Fi に流している知らせと同じ中身を返す。
	mux.HandleFunc("GET /pair/who", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(n.makeBeacon(false))
	})
	mux.HandleFunc("POST /pair/start", func(w http.ResponseWriter, r *http.Request) {
		var in pairStart
		if json.NewDecoder(io.LimitReader(r.Body, 4000)).Decode(&in) != nil || in.ID == "" || len(in.ID) > 40 || len(in.Commit) != 32 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		k, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			http.Error(w, "error", http.StatusInternalServerError)
			return
		}
		nonce := make([]byte, 16)
		rand.Read(nonce)
		n.mu.Lock()
		if p := n.pairIn; p != nil && p.code != "" && time.Now().Before(p.until) && !p.declined && !p.delivered {
			n.mu.Unlock()
			http.Error(w, "busy", http.StatusConflict)
			return
		}
		p := &pairIn{sid: ids.New(16), id: in.ID, name: names.Clean(in.Name), kind: in.Kind, addr: net.JoinHostPort(ip, in.Port),
			commit: in.Commit, key: k, nonce: nonce, until: time.Now().Add(pairFor), give: pairGive(in.Members, n.members())}
		n.pairIn = p
		rep := pairStartReply{SID: p.sid, ID: n.cfg.ID, Name: n.cfg.Name, Kind: kindOfPC(), Pub: k.PublicKey().Bytes(), Nonce: nonce, Members: n.members()}
		n.mu.Unlock()
		writeJSON(w, rep)
	})
	mux.HandleFunc("POST /pair/reveal", func(w http.ResponseWriter, r *http.Request) {
		var in pairReveal
		json.NewDecoder(io.LimitReader(r.Body, 4000)).Decode(&in)
		n.mu.Lock()
		defer n.mu.Unlock()
		p := n.pairIn
		sum := sha256.Sum256(append(append([]byte{}, in.Pub...), in.Nonce...))
		if p == nil || !sameSecret(in.SID, p.sid) || p.code != "" || !bytes.Equal(sum[:], p.commit) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		s, err := pairSecret(p.key, in.Pub, in.Nonce, p.nonce)
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		p.secret = s
		p.code = pairCode(in.Pub, p.key.PublicKey().Bytes(), in.Nonce, p.nonce, p.give)
		n.hub.notify()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /pair/result", func(w http.ResponseWriter, r *http.Request) {
		n.mu.Lock()
		defer n.mu.Unlock()
		p := n.pairIn
		if p == nil || !sameSecret(r.FormValue("sid"), p.sid) || time.Now().After(p.until) || p.declined {
			http.Error(w, "declined", http.StatusForbidden)
			return
		}
		if !p.approved {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if p.give {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		sealed := n.sealBundle(p.secret, p.id)
		if !p.delivered {
			p.delivered = true
			n.admit(&Peer{ID: p.id, Name: p.name, Kind: p.kind, Addr: p.addr, AutoCopy: true})
			n.save()
			n.hub.notify()
		}
		w.Write(sealed)
	})
	mux.HandleFunc("POST /pair/give", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		n.mu.Lock()
		p := n.pairIn
		if p == nil || !sameSecret(r.FormValue("sid"), p.sid) || !p.give || !p.approved || p.delivered || time.Now().After(p.until) {
			n.mu.Unlock()
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		bd, err := openBundle(p.secret, b, p.id, p.addr)
		if err != nil {
			n.mu.Unlock()
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		p.delivered = true
		n.applyBundle(bd)
		n.peerLocked(p.id).lastSeen = time.Now()
		n.mu.Unlock()
		n.changed()
		w.WriteHeader(http.StatusNoContent)
	})
}

// members は、今の組に結び付いた相手の数を返す。
// 証明書を渡しただけの iPhone も、組が変わると入れ直しになるので数に入れる。
func (n *Node) members() int {
	c := len(n.cfg.Peers)
	for _, x := range n.cfg.Clients {
		if !x.Revoked {
			c++
		}
	}
	if n.cfg.CertGiven {
		c++
	}
	return c
}

// sealBundle は、n.mu を持った状態で呼ぶ。
func (n *Node) sealBundle(secret []byte, to string) []byte {
	b := pairBundle{Group: n.cfg.Group, CertGiven: n.cfg.CertGiven}
	b.Members = n.memberList()
	b.Peers = append(b.Peers, n.selfPeer())
	for _, o := range n.cfg.Peers {
		if o.ID != to {
			b.Peers = append(b.Peers, o)
		}
	}
	for _, c := range n.cfg.Clients {
		b.Clients = append(b.Clients, c)
	}
	plain, _ := json.Marshal(b)
	g := gcm(secret)
	nonce := make([]byte, g.NonceSize())
	rand.Read(nonce)
	return g.Seal(nonce, nonce, plain, nil)
}

func openBundle(secret, b []byte, from, addr string) (*pairBundle, error) {
	g := gcm(secret)
	if len(b) < g.NonceSize() {
		return nil, errors.New("短すぎる")
	}
	plain, err := g.Open(nil, b[:g.NonceSize()], b[g.NonceSize():], nil)
	if err != nil {
		return nil, err
	}
	var bd pairBundle
	if err := json.Unmarshal(plain, &bd); err != nil {
		return nil, err
	}
	if bd.Group.ID == "" {
		return nil, errors.New("組の情報が無い")
	}
	for _, o := range append(slices.Clone(bd.Peers), bd.Members...) {
		if o != nil && o.ID == from {
			o.Addr = addr
		}
	}
	return &bd, nil
}

// applyBundle は、受け取った組に移る。n.mu を持った状態で呼ぶ。
func (n *Node) applyBundle(b *pairBundle) {
	n.cfg.Group, n.cfg.CertGiven = b.Group, b.CertGiven
	n.cfg.Peers, n.cfg.Gone = map[string]*Peer{}, map[string]*Peer{}
	n.peers = map[string]*peerState{}
	list := b.Members
	if list == nil {
		list = b.Peers
	}
	n.mergeMembers(list)
	n.forgetOld(n.cfg.ID, n.opt.Machine)
	for _, c := range b.Clients {
		n.cfg.Clients[c.ID] = c
	}
	n.cert = nil
	n.save()
}

// answerPair は、番号を見比べた人の答えを受け取る。
func (n *Node) answerPair(ok bool) {
	n.mu.Lock()
	if p := n.pairIn; p != nil && p.code != "" && !p.delivered {
		p.approved, p.declined = ok, !ok
	}
	n.mu.Unlock()
	n.hub.notify()
}

func (n *Node) pairClient() *http.Client {
	return &http.Client{Timeout: 8 * time.Second, CheckRedirect: stay, Transport: &http.Transport{
		// 登録前なので相手の証明書はまだ確かめられない。代わりに、両方の画面の番号を人が見比べる。
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13},
	}}
}

func (n *Node) startPair(addr string) error {
	if !strings.Contains(addr, ":") {
		addr = net.JoinHostPort(addr, "443")
	}
	host, _, err := net.SplitHostPort(addr)
	if ip := net.ParseIP(host); err != nil || ip == nil || !cert.IsLAN(ip) {
		return errors.New("相手の PC に表示されているアドレスを入力してください（例: 192.168.1.10）")
	}
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	nonce := make([]byte, 16)
	rand.Read(nonce)
	pub := k.PublicKey().Bytes()
	commit := sha256.Sum256(append(append([]byte{}, pub...), nonce...))
	me := n.self()
	n.mu.Lock()
	port, mine := n.httpsPort, n.members()
	n.mu.Unlock()
	c := n.pairClient()
	post := func(path string, in, out any) error {
		b, _ := json.Marshal(in)
		r, err := c.Post("https://"+addr+path, "application/json", bytes.NewReader(b))
		if err != nil {
			return errors.New("相手の PC に接続できません。同じ Wi-Fi に接続され、LocalDesk が起動しているか確認してください")
		}
		defer r.Body.Close()
		if r.StatusCode == http.StatusConflict {
			return errors.New("相手の PC は別の接続を処理しています。少し待ってからもう一度お試しください")
		}
		if r.StatusCode >= 300 {
			return errors.New("相手の PC が接続を拒否しました")
		}
		if out != nil {
			return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(out)
		}
		return nil
	}
	var rep pairStartReply
	if err := post("/pair/start", pairStart{ID: me.ID, Name: me.Name, Kind: me.Kind, Port: port, Commit: commit[:], Members: mine}, &rep); err != nil {
		return err
	}
	if rep.ID == me.ID {
		return errors.New("この PC 自身のアドレスです")
	}
	if mine > 0 && rep.Members > 0 {
		return errors.New("両方の Desk に、すでにほかのデバイスがあります。どちらかの PC の設定で「Desk から退出」を選択してから、もう一度お試しください")
	}
	give := pairGive(mine, rep.Members)
	secret, err := pairSecret(k, rep.Pub, nonce, rep.Nonce)
	if err != nil {
		return err
	}
	if err := post("/pair/reveal", pairReveal{SID: rep.SID, Pub: pub, Nonce: nonce}, nil); err != nil {
		return err
	}
	p := &pairOut{sid: rep.SID, addr: addr, name: names.Clean(rep.Name), code: pairCode(pub, rep.Pub, nonce, rep.Nonce, give), state: "wait", until: time.Now().Add(pairFor),
		give: give, hostID: rep.ID, kind: rep.Kind, secret: secret}
	n.mu.Lock()
	n.pairOut = p
	n.mu.Unlock()
	n.hub.notify()
	go n.awaitPair(p, c, rep.ID, secret)
	return nil
}

func (n *Node) awaitPair(p *pairOut, c *http.Client, hostID string, secret []byte) {
	fail := func(msg string) {
		n.mu.Lock()
		p.state, p.msg = "failed", msg
		n.mu.Unlock()
		n.hub.notify()
	}
	for time.Now().Before(p.until) {
		select {
		case <-n.quit:
			return
		case <-time.After(700 * time.Millisecond):
		}
		n.mu.Lock()
		stop := n.pairOut != p
		n.mu.Unlock()
		if stop {
			return
		}
		r, err := c.Get("https://" + p.addr + "/pair/result?sid=" + p.sid)
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		r.Body.Close()
		if r.StatusCode == http.StatusAccepted {
			continue
		}
		if (r.StatusCode != 200 || p.give) && (r.StatusCode != http.StatusNoContent || !p.give) {
			fail("相手の PC で許可されませんでした")
			return
		}
		var bd *pairBundle
		if r.StatusCode == 200 {
			if bd, err = openBundle(secret, b, hostID, p.addr); err != nil {
				fail("接続の情報を読み取れませんでした")
				return
			}
		}
		n.mu.Lock()
		p.bundle, p.state = bd, "ready"
		n.mu.Unlock()
		n.finishPair(p)
		n.hub.notify()
		return
	}
	fail("時間切れです。もう一度お試しください")
}

// confirmPair は、こちらの画面でも番号が同じだと人が確かめたことを受け取る。
func (n *Node) confirmPair(ok bool) {
	n.mu.Lock()
	p := n.pairOut
	if p != nil {
		if ok {
			p.okHere = true
		} else {
			n.pairOut = nil
		}
	}
	n.mu.Unlock()
	if p != nil && ok {
		n.finishPair(p)
	}
	n.hub.notify()
}

// finishPair は、両方の画面で番号が確かめられたら組を 1 つにまとめる。
func (n *Node) finishPair(p *pairOut) {
	n.mu.Lock()
	if !p.okHere || p.state != "ready" {
		n.mu.Unlock()
		return
	}
	p.state = "sending"
	if !p.give {
		n.applyBundle(p.bundle)
		// いま話した相手なので、次の知らせを待たずにオンラインと出す。
		n.peerLocked(p.hostID).lastSeen = time.Now()
		p.state = "done"
		n.mu.Unlock()
		n.changed()
		return
	}
	sealed := n.sealBundle(p.secret, p.hostID)
	n.mu.Unlock()
	r, err := n.pairClient().Post("https://"+p.addr+"/pair/give?sid="+p.sid, "application/octet-stream", bytes.NewReader(sealed))
	ok := err == nil && r.StatusCode == http.StatusNoContent
	if err == nil {
		r.Body.Close()
	}
	n.mu.Lock()
	if ok {
		p.state = "done"
		n.admit(&Peer{ID: p.hostID, Name: p.name, Kind: p.kind, Addr: p.addr, AutoCopy: true})
		n.peerLocked(p.hostID).lastSeen = time.Now()
		n.save()
	} else {
		p.state, p.msg = "failed", "相手の PC に届きませんでした。もう一度お試しください"
	}
	n.mu.Unlock()
	n.changed()
}

// leaveGroup は、この PC を共有フォルダの仲間から外す。ファイルは手元に残る。
func (n *Node) leaveGroup() error {
	g, err := cert.NewGroup()
	if err != nil {
		return err
	}
	to := n.peerList(false)
	c, secret := n.peerHTTP()
	c.Timeout = 5 * time.Second
	n.mu.Lock()
	n.touchSelf()
	bye := n.selfPeer()
	bye.Gone = true
	n.cfg.Group = g
	n.cfg.Peers, n.cfg.Gone = map[string]*Peer{}, map[string]*Peer{}
	n.cfg.Clients = map[string]*Client{}
	n.cfg.CertGiven = false
	n.peers = map[string]*peerState{}
	n.cert = nil
	err = n.save()
	n.mu.Unlock()
	// 残った PC の一覧からも、この PC を外してもらう。
	tell(c, secret, "", to, bye)
	n.hub.notify()
	return err
}
