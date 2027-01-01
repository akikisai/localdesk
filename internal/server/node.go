// Package server は、PC どうしの同期と、画面や iPhone に見せる HTTP を受け持つ。
package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"localdesk/internal/cert"
	"localdesk/internal/ids"
	"localdesk/internal/platform"
	"localdesk/internal/store"
	"localdesk/internal/update"
)

// Client は、ブラウザーで参加する端末を表す。全 PC で共有し、どの PC につないでも通るようにする。
type Client struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	TokenHash string `json:"tokenHash"`
	AddedAt   int64  `json:"addedAt"`
	Ver       int64  `json:"ver"`
	Revoked   bool   `json:"revoked,omitempty"`
	Main      string `json:"main,omitempty"`   // 同じ機器の、まとめた先の登録
	Seen      string `json:"seen,omitempty"`   // どの機器から来たか
	Lang      string `json:"lang,omitempty"`   // 選んだ表示言語
	Toured    bool   `json:"toured,omitempty"` // 使い方の案内を見終えた
}

type Peer struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Addr     string `json:"addr"`
	AutoCopy bool   `json:"autoCopy"`
	// Machine は、アプリを入れ直しても変わらない、機械と利用者の目印。1.3.0 までの PC は知らせない。
	Machine string `json:"machine,omitempty"`
	// Ver、Gone、Next の意味は members.go にある。Next は、入れ直して代わりに使うようになった登録の番号。
	Ver  int64  `json:"ver,omitempty"`
	Gone bool   `json:"gone,omitempty"`
	Next string `json:"next,omitempty"`
}

type Config struct {
	ID         string             `json:"id"`
	Name       string             `json:"name"`
	Workspace  string             `json:"workspace"`
	AutoCopy   bool               `json:"autoCopy"`
	Lang       string             `json:"lang,omitempty"`
	Toured     bool               `json:"toured,omitempty"`
	Group      cert.Group         `json:"group"`
	Peers      map[string]*Peer   `json:"peers"`
	Gone       map[string]*Peer   `json:"gone,omitempty"` // 外した PC
	Ver        int64              `json:"ver,omitempty"`  // この PC の登録の版
	Machine    string             `json:"machine,omitempty"`
	Clients    map[string]*Client `json:"clients"`
	LocalToken string             `json:"localToken"`
	CertGiven  bool               `json:"certGiven"`
	// 自動で確認する方を既定にするため、しないことを記録する。
	ManualUpdate bool `json:"manualUpdate,omitempty"`
}

// Options は、テストで 1 台の中に複数の PC を立てるために差し替える値を持つ。
type Options struct {
	Home       string
	Bind       string
	HTTPSPorts []string
	HTTPPorts  []string
	LocalPort  string
	Quiet      bool // 自動検出の送受信をしない
	Tick       time.Duration
	MAC        func(ip string) string
	Version    string // 空なら更新を確認しない
	UpdateFrom string // 更新の配布元。空なら公開しているリポジトリ
	Exe        string
	Machine    string // Peer.Machine として知らせる値
}

type peerState struct {
	pulling  sync.Mutex
	lastSeen time.Time
	started  int64
	epoch    string
	seq      int64
	avail    map[string]string // key(path) → この PC が持っている中身のハッシュ
	online   []string          // その PC につながっている端末
	around   []string          // その PC が直接話せている PC と、そこの端末
	failed   string
}

type transfer struct {
	Path  string `json:"path"`
	From  string `json:"from"`
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	Left  int    `json:"left"`
}

type retry struct {
	until time.Time
	tries int
}

type Node struct {
	opt     Options
	started int64
	epoch   string

	mu      sync.Mutex
	cfg     Config
	store   *store.Store
	problem string
	peers   map[string]*peerState
	found   map[string]*beacon
	seenIP  map[string]string // 登録 → 最後に来た IP アドレス
	xfer    *transfer
	retry   map[string]*retry // 取り込めなかった中身と、次に試す時刻
	full    int               // 空き容量が足りずに取り込めていない件数
	working atomic.Int64
	cert    *tls.Certificate
	certKey string
	invite  *invite
	pairIn  *pairIn
	pairOut *pairOut

	httpsPort, httpPort string
	localURL            string
	servers             []*http.Server
	lanUp               bool
	lanErr              string

	me    atomic.Pointer[store.Origin] // Store がロック中にも読む、この PC の写し
	hub   *hub
	poke  chan struct{}
	quit  chan struct{}
	once  sync.Once
	loops sync.WaitGroup // 裏で回り続ける処理。終わるときに待つ
	ended chan struct{}  // 後始末まで終わると閉じる
	ctx   context.Context
	up    *update.Updater
}

func kindOfPC() string {
	if runtime.GOOS == "windows" {
		return "windows"
	}
	return "mac"
}

func defaultName() string {
	h, _ := os.Hostname()
	h = strings.TrimSuffix(h, ".local")
	if h == "" {
		h = "この PC"
	}
	return h
}

func New(opt Options) (*Node, error) {
	if err := os.MkdirAll(opt.Home, 0o700); err != nil {
		return nil, err
	}
	if opt.MAC == nil {
		opt.MAC = platform.MAC
	}
	n := &Node{ended: make(chan struct{}), seenIP: map[string]string{}, retry: map[string]*retry{}, opt: opt, started: store.NowMs(), epoch: ids.New(8), peers: map[string]*peerState{}, found: map[string]*beacon{},
		hub: newHub(), poke: make(chan struct{}, 1), quit: make(chan struct{})}
	n.ctx, n.up = quitContext(n.quit), newUpdater(opt, n.hub.notify)
	b, err := os.ReadFile(filepath.Join(opt.Home, "config.json"))
	switch {
	case err == nil:
		if err := json.Unmarshal(b, &n.cfg); err != nil || n.cfg.ID == "" {
			// 書き込みの途中で電源が切れたときは、前に起動できたときの設定に戻す。
			log.Println("設定を読めないため、控えに戻します:", err)
			os.Rename(filepath.Join(opt.Home, "config.json"), filepath.Join(opt.Home, "config.json.broken"))
			n.cfg = Config{}
			old, berr := os.ReadFile(filepath.Join(opt.Home, "config.json.bak"))
			if berr != nil || json.Unmarshal(old, &n.cfg) != nil || n.cfg.ID == "" {
				g, err := cert.NewGroup()
				if err != nil {
					return nil, err
				}
				n.cfg = Config{ID: ids.New(8), Name: defaultName(), AutoCopy: true, Group: g}
			}
		}
	case errors.Is(err, fs.ErrNotExist):
		g, err := cert.NewGroup()
		if err != nil {
			return nil, err
		}
		n.cfg = Config{ID: ids.New(8), Name: defaultName(), AutoCopy: true, Group: g}
	default:
		return nil, err
	}
	if n.cfg.Peers == nil {
		n.cfg.Peers = map[string]*Peer{}
	}
	if n.cfg.Gone == nil {
		n.cfg.Gone = map[string]*Peer{}
	}
	if n.cfg.Ver == 0 || n.cfg.Machine != opt.Machine {
		n.cfg.Machine = opt.Machine
		n.touchSelf()
	}
	if n.cfg.Clients == nil {
		n.cfg.Clients = map[string]*Client{}
	}
	n.cfg.LocalToken = ids.New(24)
	if err := n.save(); err != nil {
		return nil, err
	}
	if b, err := os.ReadFile(filepath.Join(opt.Home, "config.json")); err == nil {
		writeFileSync(filepath.Join(opt.Home, "config.json.bak"), b)
	}
	if n.cfg.Workspace != "" {
		// フォルダが消えているときに黙って作り直すと、空の共有フォルダとして扱われてしまう。
		if _, err := os.Stat(filepath.Join(n.cfg.Workspace, store.MetaDir)); err != nil {
			n.problem = "missing"
		} else if err := n.openWorkspace(n.cfg.Workspace); err != nil {
			return nil, err
		}
	}
	return n, nil
}

// save は、n.mu を持たずに呼んでもよいように、書き込みだけを行う。
func (n *Node) save() error {
	b, err := json.MarshalIndent(n.cfg, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(n.opt.Home, "config.json")
	return writeFileSync(p, b)
}

// writeFileSync は、書き切ってから入れ替える。途中で電源が切れても、前の中身か新しい中身のどちらかが残る。
func writeFileSync(p string, b []byte) error {
	f, err := os.OpenFile(p+".new", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(p+".new", p)
}

// busy は、ファイルを送り受けしている間、PC が自動でスリープしないようにする。戻り値を呼ぶと終わる。
func (n *Node) busy() func() {
	if n.working.Add(1) == 1 && !n.opt.Quiet {
		go func() {
			for n.working.Load() > 0 {
				platform.StayAwake()
				select {
				case <-n.quit:
					return
				case <-time.After(30 * time.Second):
				}
			}
		}()
	}
	var once sync.Once
	return func() { once.Do(func() { n.working.Add(-1) }) }
}

func (n *Node) self() store.Origin {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.selfLocked()
}

func (n *Node) selfLocked() store.Origin {
	return store.Origin{ID: n.cfg.ID, Name: n.cfg.Name, Kind: kindOfPC()}
}

func (n *Node) getStore() *store.Store {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.problem != "" {
		return nil
	}
	return n.store
}

// changed は、画面とほかの PC に変更を知らせる。続けて呼ばれてもまとめて 1 回にする。
func (n *Node) changed() {
	n.hub.notify()
	n.wake()
}

func (n *Node) wake() {
	select {
	case n.poke <- struct{}{}:
	default:
	}
}

func (n *Node) Start() error {
	if err := n.startLocal(); err != nil {
		return err
	}
	if n.cfg.Workspace != "" {
		n.startLAN()
	}
	n.loops.Go(n.scanLoop)
	n.loops.Go(n.syncLoop)
	n.loops.Go(n.fetchLoop)
	n.loops.Go(n.updateLoop)
	return nil
}

// URL は、この PC の画面を開くアドレスを返す。合言葉を含むので、ほかの端末には見せない。
func (n *Node) URL() string { return n.localURL + "/?k=" + n.cfg.LocalToken }

func (n *Node) Stop() {
	n.once.Do(func() {
		close(n.quit)
		n.mu.Lock()
		srv, st := n.servers, n.store
		n.mu.Unlock()
		if st != nil {
			st.Flush()
		}
		// 通信を見張るソフトが入った PC では、閉じる処理が数秒待たされることがある。
		// 記録は保存し終えているので、待たずに終わらせる。
		go func() {
			n.sayBye()
			for _, s := range srv {
				s.Close()
			}
			n.loops.Wait()
			if st != nil {
				st.Flush()
			}
			close(n.ended)
		}()
		select {
		case <-n.ended:
		case <-time.After(500 * time.Millisecond):
		}
	})
}

func (n *Node) startLocal() error {
	l, err := net.Listen("tcp", "127.0.0.1:"+n.opt.LocalPort)
	if err != nil {
		if l, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return err
		}
	}
	host := l.Addr().String()
	n.localURL = "http://" + host
	n.serve(&http.Server{Handler: n.localHandler(host)}, l)
	return nil
}

func (n *Node) serve(s *http.Server, l net.Listener) {
	s.ReadHeaderTimeout = 15 * time.Second
	s.ErrorLog = log.New(nullWriter{}, "", 0)
	n.mu.Lock()
	n.servers = append(n.servers, s)
	n.mu.Unlock()
	go s.Serve(l)
}

type nullWriter struct{}

func (nullWriter) Write(b []byte) (int, error) { return len(b), nil }

func listenFirst(bind string, ports []string) (net.Listener, string, error) {
	var last error
	for _, p := range ports {
		l, err := net.Listen("tcp4", net.JoinHostPort(bind, p))
		if err == nil {
			_, port, _ := net.SplitHostPort(l.Addr().String())
			return l, port, nil
		}
		last = err
	}
	return nil, "", last
}

func (n *Node) startLAN() {
	n.mu.Lock()
	if n.lanUp {
		n.mu.Unlock()
		return
	}
	n.lanUp = true
	n.mu.Unlock()
	l, port, err := listenFirst(n.opt.Bind, n.opt.HTTPSPorts)
	if err != nil {
		n.mu.Lock()
		n.lanErr = "ほかのデバイスからの接続を受け付けられません: " + err.Error()
		n.mu.Unlock()
		return
	}
	hl, hport, herr := listenFirst(n.opt.Bind, n.opt.HTTPPorts)
	n.mu.Lock()
	n.httpsPort, n.httpPort = port, hport
	n.mu.Unlock()
	tc := &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"h2", "http/1.1"}, GetCertificate: n.getCert}
	s := &http.Server{Handler: n.lanHandler(), TLSConfig: tc}
	s.Protocols = new(http.Protocols)
	s.Protocols.SetHTTP1(true)
	s.Protocols.SetHTTP2(true)
	n.serve(s, tls.NewListener(l, tc))
	if herr == nil {
		n.serve(&http.Server{Handler: n.setupHandler()}, hl)
	}
	if !n.opt.Quiet {
		go n.discover()
		go n.answerName()
	}
}

// getCert は、Wi-Fi が変わってアドレスが変わったら証明書を作り直す。
func (n *Node) getCert(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	var ips []net.IP
	k := time.Now().Format("2006-01")
	for _, a := range lanAddrs() {
		ips = append(ips, a.ip)
		k += a.ip.String() + ","
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	k += n.cfg.Group.ID
	if n.cert == nil || n.certKey != k {
		c, err := n.cfg.Group.Leaf(append(ips, net.IPv4(127, 0, 0, 1)))
		if err != nil {
			return nil, err
		}
		n.cert, n.certKey = c, k
	}
	return n.cert, nil
}

// lanURL は、ほかの端末に見せるアドレスを組み立てる。
func (n *Node) lanURL(scheme, host string) string {
	n.mu.Lock()
	port := n.httpsPort
	if scheme == "http" {
		port = n.httpPort
	}
	n.mu.Unlock()
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		return scheme + "://" + host
	}
	return scheme + "://" + net.JoinHostPort(host, port)
}
