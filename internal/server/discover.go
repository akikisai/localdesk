package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"localdesk/internal/cert"
	"localdesk/internal/platform"
)

const (
	beaconPort  = 47811
	beaconEvery = 3 * time.Second
	aliveFor    = 11 * time.Second
	nameTTL     = 30
)

var beaconGroup = &net.UDPAddr{IP: net.IPv4(239, 255, 83, 71), Port: beaconPort}
var mdnsGroup = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

// beacon は、同じ Wi-Fi にいる PC へ「起動している」と知らせる中身を表す。
type beacon struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Port    string `json:"port"`
	Started int64  `json:"started"`
	Group   string `json:"group"`
	Bye     bool   `json:"bye,omitempty"`
	MAC     string `json:"mac"`

	addr string
	seen time.Time
	keep time.Duration // 一覧に残す時間
}

func (b beacon) sign(secret string) string {
	m := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(m, "beacon\n%s\n%s\n%d\n%s\n%v", b.ID, b.Port, b.Started, b.Group, b.Bye)
	return hex.EncodeToString(m.Sum(nil))
}

type lanAddr struct {
	ifi net.Interface
	ip  net.IP
	net *net.IPNet
}

// lanAddrs は、Wi-Fi と有線のアドレスを返す。VPN と仮想マシン用のものは外す。
func lanAddrs() []lanAddr {
	var out []lanAddr
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagMulticast == 0 || i.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		name := strings.ToLower(i.Name)
		virtual := false
		for _, v := range []string{"bridge", "vmenet", "vmnet", "docker", "veth", "virtualbox", "vmware", "vethernet", "awdl", "llw", "utun", "tailscale"} {
			virtual = virtual || strings.Contains(name, v)
		}
		if virtual {
			continue
		}
		as, _ := i.Addrs()
		for _, a := range as {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
				out = append(out, lanAddr{i, n.IP.To4(), n})
			}
		}
	}
	return out
}

func (n *Node) makeBeacon(bye bool) []byte {
	n.mu.Lock()
	defer n.mu.Unlock()
	b := beacon{ID: n.cfg.ID, Name: n.cfg.Name, Kind: kindOfPC(), Port: n.httpsPort, Started: n.started, Group: n.cfg.Group.ID, Bye: bye}
	b.MAC = b.sign(n.cfg.Group.Secret)
	out, _ := json.Marshal(b)
	return out
}

// onInterfaces は、使えるネットワークごとに受信口を 1 つ保ち、Wi-Fi の切り替えに追従する。
func (n *Node) onInterfaces(group *net.UDPAddr, every time.Duration, send func(*net.UDPConn, lanAddr), recv func(*net.UDPConn, lanAddr, []byte, *net.UDPAddr)) {
	type sock struct {
		c *net.UDPConn
		a lanAddr
	}
	socks := map[string]*sock{}
	var mu sync.Mutex
	t := time.NewTicker(every)
	defer t.Stop()
	last := time.Now().Round(0)
	for {
		// スリープから戻ったら、受信の登録が外れていることがあるので作り直す。
		if at := time.Now().Round(0); at.Sub(last) > every+15*time.Second {
			mu.Lock()
			for k, s := range socks {
				s.c.Close()
				delete(socks, k)
			}
			mu.Unlock()
			last = at
		} else {
			last = at
		}
		now := map[string]bool{}
		for _, a := range lanAddrs() {
			k := a.ifi.Name + a.ip.String()
			now[k] = true
			mu.Lock()
			s := socks[k]
			mu.Unlock()
			if s == nil {
				c, err := net.ListenMulticastUDP("udp4", &a.ifi, group)
				if err != nil {
					continue
				}
				platform.TuneMulticast(c)
				s = &sock{c, a}
				mu.Lock()
				socks[k] = s
				mu.Unlock()
				go func() {
					buf := make([]byte, 9000)
					for {
						m, from, err := s.c.ReadFromUDP(buf)
						if err != nil {
							s.c.Close()
							mu.Lock()
							if socks[k] == s {
								delete(socks, k)
							}
							mu.Unlock()
							return
						}
						recv(s.c, s.a, buf[:m], from)
					}
				}()
			}
			send(s.c, a)
		}
		mu.Lock()
		for k, s := range socks {
			if !now[k] {
				s.c.Close()
			}
		}
		mu.Unlock()
		select {
		case <-n.quit:
			mu.Lock()
			for _, s := range socks {
				s.c.Close()
			}
			mu.Unlock()
			return
		case <-t.C:
		}
	}
}

func broadcastOf(a lanAddr) net.IP {
	m := a.net.Mask
	if len(m) == 16 {
		m = m[12:]
	}
	b := make(net.IP, 4)
	for i := range b {
		b[i] = a.ip[i] | ^m[i]
	}
	return b
}

func (n *Node) discover() {
	n.onInterfaces(beaconGroup, beaconEvery, func(c *net.UDPConn, a lanAddr) {
		msg := n.makeBeacon(false)
		c.WriteToUDP(msg, beaconGroup)
		// マルチキャストを通さない Wi-Fi でも、こちらなら届くことがある。
		c.WriteToUDP(msg, &net.UDPAddr{IP: broadcastOf(a), Port: beaconPort})
	}, func(_ *net.UDPConn, _ lanAddr, msg []byte, from *net.UDPAddr) {
		var b beacon
		if json.Unmarshal(msg, &b) == nil {
			n.onBeacon(b, from.IP.String())
		}
	})
}

func (n *Node) sayBye() {
	if n.opt.Quiet {
		return
	}
	n.mu.Lock()
	up := n.lanUp
	n.mu.Unlock()
	if !up {
		return
	}
	msg := n.makeBeacon(true)
	for _, a := range lanAddrs() {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: a.ip})
		if err != nil {
			continue
		}
		c.WriteToUDP(msg, beaconGroup)
		c.WriteToUDP(msg, &net.UDPAddr{IP: broadcastOf(a), Port: beaconPort})
		go c.Close()
	}
}

func (n *Node) onBeacon(b beacon, ip string) {
	if b.ID == "" || len(b.ID) > 40 || len(b.Name) > 200 || b.Port == "" {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if b.ID == n.cfg.ID {
		return
	}
	b.addr, b.seen, b.keep = net.JoinHostPort(ip, b.Port), time.Now(), max(b.keep, aliveFor)
	if b.Group != n.cfg.Group.ID {
		if b.Bye {
			delete(n.found, b.ID)
		} else if len(n.found) < 50 {
			if n.found[b.ID] == nil {
				defer n.hub.notify()
			}
			n.found[b.ID] = &b
		}
		return
	}
	if !hmac.Equal([]byte(b.sign(n.cfg.Group.Secret)), []byte(b.MAC)) {
		return
	}
	delete(n.found, b.ID)
	p := n.cfg.Peers[b.ID]
	if p == nil && b.Bye {
		return
	}
	if p == nil {
		// 外したあとでも、起動して知らせてきたなら、まだこの Desk にいる。
		n.admit(&Peer{ID: b.ID, Name: b.Name, Kind: b.Kind, AutoCopy: true})
		p = n.cfg.Peers[b.ID]
	}
	// 名前の変更は、この直後の同期で届く。
	if p.Addr != b.addr {
		p.Addr = b.addr
		n.save()
	}
	st := n.peerLocked(b.ID)
	was := n.aliveLocked(b.ID)
	st.started = b.Started
	if b.Bye {
		st.lastSeen = time.Time{}
	} else {
		st.lastSeen = time.Now()
	}
	if was != n.aliveLocked(b.ID) {
		n.hub.notify()
		n.wake()
	}
}

// look は、1 つのアドレスに LocalDesk があるかを尋ねる。
func (n *Node) look(ctx context.Context, c *http.Client, host, port string) {
	req, err := http.NewRequestWithContext(ctx, "GET", "https://"+net.JoinHostPort(host, port)+"/pair/who", nil)
	if err != nil {
		return
	}
	r, err := c.Do(req)
	if err != nil {
		return
	}
	defer r.Body.Close()
	var b beacon
	if r.StatusCode == 200 && json.NewDecoder(io.LimitReader(r.Body, 4000)).Decode(&b) == nil && b.Port == port {
		b.keep = 3 * time.Minute
		n.onBeacon(b, host)
	}
}

// search は、知らせが届かない Wi-Fi で、同じ範囲のアドレスを 1 つずつ尋ねる。
// 画面で頼まれたときだけ行い、範囲は自分のアドレスの前後 254 個までにする。
func (n *Node) search(ctx context.Context) {
	c := n.pairClient()
	c.Timeout = 2 * time.Second
	c.Transport.(*http.Transport).DialContext = (&net.Dialer{Timeout: 700 * time.Millisecond}).DialContext
	slots := make(chan struct{}, 64)
	var wg sync.WaitGroup
	for _, a := range lanAddrs() {
		for _, host := range around(a) {
			for _, port := range []string{"443", "8443"} {
				select {
				case slots <- struct{}{}:
				case <-ctx.Done():
					wg.Wait()
					return
				}
				wg.Add(1)
				go func() {
					defer wg.Done()
					defer func() { <-slots }()
					n.look(ctx, c, host, port)
				}()
			}
		}
	}
	wg.Wait()
}

// around は、同じネットワークにあるアドレスを、自分を除いて返す。
func around(a lanAddr) []string {
	var out []string
	for i := 1; i < 255; i++ {
		ip := net.IPv4(a.ip[0], a.ip[1], a.ip[2], byte(i)).To4()
		if a.net.Contains(ip) && !ip.Equal(a.ip) && !ip.Equal(broadcastOf(a)) {
			out = append(out, ip.String())
		}
	}
	return out
}

func (n *Node) peerLocked(id string) *peerState {
	st := n.peers[id]
	if st == nil {
		st = &peerState{avail: map[string]string{}}
		n.peers[id] = st
	}
	return st
}

func (n *Node) aliveLocked(id string) bool {
	st := n.peers[id]
	return st != nil && time.Since(st.lastSeen) < aliveFor
}

// ownsName は、localdesk.local を受け持つ番かを返す。
// 起動が最も早い PC が受け持ち、終了したら次に早い PC が自動で引き継ぐ。
func (n *Node) ownsName() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	for id, st := range n.peers {
		if n.cfg.Peers[id] == nil || !n.aliveLocked(id) || st.started == 0 {
			continue
		}
		if st.started < n.started || (st.started == n.started && id < n.cfg.ID) {
			return false
		}
	}
	return true
}

// answerName は、localdesk.local の問い合わせにこの PC のアドレスを返す。
func (n *Node) answerName() {
	told := map[string]time.Time{}
	n.onInterfaces(mdnsGroup, time.Second, func(c *net.UDPConn, a lanAddr) {
		own := n.ownsName()
		// 受け持ちが変わったら、端末が覚えている前のアドレスをすぐ書き換えさせる。
		if own && time.Since(told[a.ifi.Name]) > 20*time.Second {
			c.WriteToUDP(nameReply(a.ip, nil, 0), mdnsGroup)
			told[a.ifi.Name] = time.Now()
		}
		if !own {
			clear(told)
		}
	}, func(c *net.UDPConn, a lanAddr, msg []byte, from *net.UDPAddr) {
		ask, unicast, q, id := parseQuery(msg)
		if !ask || !n.ownsName() {
			return
		}
		if from.Port != 5353 {
			c.WriteToUDP(nameReply(a.ip, q, id), from)
			return
		}
		if unicast {
			c.WriteToUDP(nameReply(a.ip, nil, 0), from)
		}
		c.WriteToUDP(nameReply(a.ip, nil, 0), mdnsGroup)
	})
}

func encodeName(h string) []byte {
	var b []byte
	for _, l := range strings.Split(h, ".") {
		b = append(append(b, byte(len(l))), l...)
	}
	return append(b, 0)
}

// parseQuery は、localdesk.local を尋ねる問い合わせかを調べる。
func parseQuery(m []byte) (ask, unicast bool, question []byte, id uint16) {
	if len(m) < 12 || m[2]&0x80 != 0 {
		return
	}
	id = binary.BigEndian.Uint16(m)
	off := 12
	for range binary.BigEndian.Uint16(m[4:]) {
		start := off
		name, next := readName(m, off)
		if next < 0 || next+4 > len(m) {
			return
		}
		typ := binary.BigEndian.Uint16(m[next:])
		class := binary.BigEndian.Uint16(m[next+2:])
		off = next + 4
		if strings.EqualFold(name, cert.HostName) && (typ == 1 || typ == 28 || typ == 255) && class&0x7fff == 1 {
			ask = true
			unicast = unicast || class&0x8000 != 0
			if question == nil && start == 12 {
				question = append([]byte(nil), m[start:off]...)
			}
		}
	}
	return
}

func readName(m []byte, off int) (string, int) {
	var parts []string
	next := -1
	for hops := 0; hops < 20; {
		if off >= len(m) {
			return "", -1
		}
		l := int(m[off])
		switch {
		case l == 0:
			if next < 0 {
				next = off + 1
			}
			return strings.Join(parts, "."), next
		case l&0xc0 == 0xc0:
			if off+1 >= len(m) {
				return "", -1
			}
			if next < 0 {
				next = off + 2
			}
			off = (l&0x3f)<<8 | int(m[off+1])
			hops++
		default:
			if l > 63 || off+1+l > len(m) || len(parts) > 30 {
				return "", -1
			}
			parts = append(parts, string(m[off+1:off+1+l]))
			off += 1 + l
		}
	}
	return "", -1
}

// nameReply は、IPv4 のアドレスと「IPv6 のアドレスは無い」という答えを 1 つにまとめる。
// 後者が無いと、iPhone が IPv6 の返事を待って接続が遅れる。
func nameReply(ip net.IP, question []byte, id uint16) []byte {
	m := make([]byte, 12)
	class := uint16(0x8001)
	binary.BigEndian.PutUint16(m[2:], 0x8400)
	binary.BigEndian.PutUint16(m[6:], 1)
	binary.BigEndian.PutUint16(m[10:], 1)
	if question != nil {
		binary.BigEndian.PutUint16(m, id)
		binary.BigEndian.PutUint16(m[4:], 1)
		m = append(m, question...)
		class = 1
	}
	name := encodeName(cert.HostName)
	rr := func(typ uint16, data []byte) {
		m = append(m, name...)
		m = binary.BigEndian.AppendUint16(m, typ)
		m = binary.BigEndian.AppendUint16(m, class)
		m = binary.BigEndian.AppendUint32(m, nameTTL)
		m = binary.BigEndian.AppendUint16(m, uint16(len(data)))
		m = append(m, data...)
	}
	rr(1, ip.To4())
	rr(47, append(append([]byte(nil), name...), 0, 1, 0x40))
	return m
}
