package main

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"maps"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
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
}

type Config struct {
	ID         string             `json:"id"`
	Name       string             `json:"name"`
	Workspace  string             `json:"workspace"`
	AutoCopy   bool               `json:"autoCopy"`
	Lang       string             `json:"lang,omitempty"`
	Toured     bool               `json:"toured,omitempty"`
	Group      Group              `json:"group"`
	Peers      map[string]*Peer   `json:"peers"`
	Clients    map[string]*Client `json:"clients"`
	LocalToken string             `json:"localToken"`
	CertGiven  bool               `json:"certGiven"`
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
}

type peerState struct {
	pulling  sync.Mutex
	lastSeen time.Time
	started  int64
	epoch    string
	seq      int64
	avail    map[string]string // key(path) → この PC が持っている中身のハッシュ
	online   []string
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
	store   *Store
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

	me    atomic.Pointer[Origin] // Store がロック中にも読む、この PC の写し
	hub   *hub
	poke  chan struct{}
	quit  chan struct{}
	once  sync.Once
	loops sync.WaitGroup // 裏で回り続ける処理。終わるときに待つ
	ended chan struct{}  // 後始末まで終わると閉じる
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

func newNode(opt Options) (*Node, error) {
	if err := os.MkdirAll(opt.Home, 0o700); err != nil {
		return nil, err
	}
	if opt.MAC == nil {
		opt.MAC = macOf
	}
	n := &Node{ended: make(chan struct{}), seenIP: map[string]string{}, retry: map[string]*retry{}, opt: opt, started: nowMs(), epoch: randID(8), peers: map[string]*peerState{}, found: map[string]*beacon{},
		hub: newHub(), poke: make(chan struct{}, 1), quit: make(chan struct{})}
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
				g, err := newGroup()
				if err != nil {
					return nil, err
				}
				n.cfg = Config{ID: randID(8), Name: defaultName(), AutoCopy: true, Group: g}
			}
		}
	case errors.Is(err, fs.ErrNotExist):
		g, err := newGroup()
		if err != nil {
			return nil, err
		}
		n.cfg = Config{ID: randID(8), Name: defaultName(), AutoCopy: true, Group: g}
	default:
		return nil, err
	}
	if n.cfg.Peers == nil {
		n.cfg.Peers = map[string]*Peer{}
	}
	if n.cfg.Clients == nil {
		n.cfg.Clients = map[string]*Client{}
	}
	n.cfg.LocalToken = randID(24)
	if err := n.save(); err != nil {
		return nil, err
	}
	if b, err := os.ReadFile(filepath.Join(opt.Home, "config.json")); err == nil {
		writeFileSync(filepath.Join(opt.Home, "config.json.bak"), b)
	}
	if n.cfg.Workspace != "" {
		// フォルダが消えているときに黙って作り直すと、空の共有フォルダとして扱われてしまう。
		if _, err := os.Stat(filepath.Join(n.cfg.Workspace, metaDir)); err != nil {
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
				stayAwake()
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

func (n *Node) self() Origin {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.selfLocked()
}

func (n *Node) selfLocked() Origin {
	return Origin{ID: n.cfg.ID, Name: n.cfg.Name, Kind: kindOfPC()}
}

func (n *Node) getStore() *Store {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.problem != "" {
		return nil
	}
	return n.store
}

func (n *Node) openWorkspace(dir string) error {
	me := n.selfLocked()
	n.me.Store(&me)
	st, err := openStore(dir, func() Origin { return *n.me.Load() }, n.changed)
	if err != nil {
		return err
	}
	n.store = st
	n.problem = ""
	n.retry = map[string]*retry{}
	// 開いた記録が前と同じとは限らないので、ほかの PC とは、どちらの向きも最初から受け取り直す。
	n.epoch = randID(8)
	n.peers = map[string]*peerState{}
	return nil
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
	return nil
}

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
		c, err := n.cfg.Group.leaf(append(ips, net.IPv4(127, 0, 0, 1)))
		if err != nil {
			return nil, err
		}
		n.cert, n.certKey = c, k
	}
	return n.cert, nil
}

func (n *Node) scanLoop() {
	t := time.NewTicker(n.opt.Tick)
	defer t.Stop()
	sweep := time.Time{}
	for {
		n.mu.Lock()
		st, dir := n.store, n.cfg.Workspace
		n.mu.Unlock()
		if st != nil {
			err := st.Scan()
			n.setProblem(st, err)
			if err == nil {
				if time.Since(sweep) > time.Hour {
					st.SweepTrash()
					n.sweepCache(st)
					sweep = time.Now()
				}
				if err := st.Flush(); err != nil {
					log.Println("記録の保存に失敗:", err)
				}
			}
		} else if dir != "" {
			// 外付けディスクがつながり直したら、操作なしで再開する。
			if _, err := os.Stat(filepath.Join(dir, metaDir)); err == nil {
				n.mu.Lock()
				if n.store == nil {
					if err := n.openWorkspace(dir); err != nil {
						log.Println("LocalDesk を開けません:", err)
					}
				}
				n.mu.Unlock()
				n.changed()
			}
		}
		select {
		case <-n.quit:
			return
		case <-t.C:
		}
	}
}

func (n *Node) setProblem(st *Store, err error) {
	n.mu.Lock()
	p := ""
	if errors.Is(err, errGone) {
		p = "missing"
		if n.store == st {
			st.root.Close()
			n.store = nil
		}
	}
	diff := n.problem != p
	n.problem = p
	n.mu.Unlock()
	if diff {
		n.hub.notify()
	}
}

// setWorkspace は、共有フォルダの場所を変える。前の場所の中身は消さずにコピーする。
func (n *Node) setWorkspace(dir string) error {
	n.mu.Lock()
	old, oldDir := n.store, n.cfg.Workspace
	n.mu.Unlock()
	if old != nil && filepath.Clean(dir) == filepath.Clean(oldDir) {
		return nil
	}
	if err := checkWorkspace(dir, oldDir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if old != nil {
		old.scanMu.Lock()
		defer old.scanMu.Unlock()
		if err := copyWorkspace(old, dir); err != nil {
			return err
		}
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.openWorkspace(dir); err != nil {
		n.store = old
		return err
	}
	if old != nil {
		// 送受信の途中のものが終わってから閉じる。
		time.AfterFunc(time.Minute, func() { old.root.Close() })
	}
	n.cfg.Workspace = dir
	return n.save()
}

// defaultWorkspace は、最初に勧める保存先を返す。
// 書類フォルダがクラウドと同期していると、大きなファイルまで上がってしまうので、
// そのときだけホームの直下にする。
func defaultWorkspace() string {
	home, _ := os.UserHomeDir()
	docs, synced := documentsDir(home)
	if docs == "" || synced {
		docs = home
	}
	return filepath.Join(docs, "LocalDesk")
}

func checkWorkspace(dir, old string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("フォルダの場所は、省略せずに入力してください")
	}
	dir = filepath.Clean(dir)
	home, _ := os.UserHomeDir()
	if dir == filepath.Clean(home) || filepath.Dir(dir) == dir || strings.HasPrefix(home, dir+string(filepath.Separator)) {
		return errors.New("この場所は範囲が広すぎます。専用のフォルダを選択してください")
	}
	if home != "" && strings.HasPrefix(dir, filepath.Join(home, "Library")+string(filepath.Separator)) && runtime.GOOS == "darwin" && !strings.Contains(dir, "Mobile Documents") && !strings.Contains(dir, "CloudStorage") {
		return errors.New("システムが使用する場所は選択できません")
	}
	if old != "" {
		sep := string(filepath.Separator)
		if strings.HasPrefix(dir+sep, old+sep) || strings.HasPrefix(old+sep, dir+sep) {
			return errors.New("現在の共有フォルダの中や、それを含むフォルダは選択できません")
		}
	}
	if fi, err := os.Stat(dir); err == nil && !fi.IsDir() {
		return errors.New("フォルダを選択してください")
	}
	return nil
}

// countFiles は、選んだフォルダにすでにある共有対象のファイルを数える。
func countFiles(dir string) (count int) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fs.SkipDir
		}
		if p != dir && ignored(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			count++
		}
		if count >= 10000 {
			return fs.SkipAll
		}
		return nil
	})
	return count
}

func copyWorkspace(old *Store, dir string) error {
	if !old.Alive() {
		return errGone
	}
	if err := old.Flush(); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, metaDir)); err == nil {
		return errors.New("このフォルダは、すでに共有に使われています")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	old.mu.Lock()
	defer old.mu.Unlock()
	src := old.root.FS()
	copyOne := func(from, to string, mtime time.Time) error {
		r, err := src.Open(from)
		if err != nil {
			return err
		}
		defer r.Close()
		return copyInto(root, to, r, mtime)
	}
	// 記録は最後に置く。途中で失敗した場所が、共有フォルダとして開かれないようにするため。
	for _, e := range old.m {
		if e.Local == nil || e.Deleted {
			continue
		}
		if e.Dir {
			if err := root.MkdirAll(e.Path, 0o755); err != nil {
				return err
			}
			continue
		}
		if _, err := root.Lstat(e.Path); err == nil {
			return errors.New("移動先に同じ名前のファイルがあります: " + e.Path)
		}
		if err := copyOne(e.Path, e.Path, time.UnixMilli(e.Local.Mtime)); err != nil {
			return err
		}
	}
	if items, err := fs.ReadDir(src, trashDir); err == nil {
		for _, it := range items {
			if err := copyOne(trashDir+"/"+it.Name(), trashDir+"/"+it.Name(), time.Now()); err != nil {
				return err
			}
		}
	}
	return copyOne(indexFile, indexFile, time.Now())
}

func copyInto(root *os.Root, to string, r io.Reader, mtime time.Time) error {
	if d := path.Dir(to); d != "." {
		if err := root.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	w, err := root.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return root.Chtimes(to, mtime, mtime)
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
	tok := randID(32)
	c := &Client{ID: randID(8), Name: name, Kind: kind, TokenHash: tokenHash(tok), AddedAt: nowMs(), Ver: nowMs()}
	n.mu.Lock()
	n.cfg.Clients[c.ID] = c
	err := n.save()
	n.mu.Unlock()
	n.changed()
	return *c, tok, err
}

func (n *Node) mergeClients(in []*Client) {
	n.mu.Lock()
	diff := false
	for _, c := range in {
		if c == nil || c.ID == "" {
			continue
		}
		if o := n.cfg.Clients[c.ID]; o == nil || c.Ver > o.Ver {
			// 別の PC で名前などが後から変わっても、登録の解除とまとめた先は消さない。
			if o != nil {
				c.Revoked = c.Revoked || o.Revoked
				if c.Main == "" {
					c.Main = o.Main
				}
			}
			n.cfg.Clients[c.ID] = c
			diff = true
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
	slices.SortFunc(out, func(a, b *Client) int { return int(a.AddedAt - b.AddedAt) })
	return out
}
