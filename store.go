package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	metaDir   = ".localdesk"
	trashDir  = metaDir + "/trash"
	tmpDir    = metaDir + "/tmp"
	indexFile = metaDir + "/index.json"

	trashKeep = 7 * 24 * time.Hour
	histMax   = 30
)

var (
	errGone     = errors.New("共有フォルダが見つかりません")
	errBadPath  = errors.New("この名前は使用できません。先頭のドットや、: / \\ * ? などの記号は使えません")
	errStale    = errors.New("ほかのデバイスで更新されています")
	errNotFound = errors.New("ファイルが見つかりません")
)

// Origin は、ファイルを入れた端末や消した端末を表す。
type Origin struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// Local は、この PC のディスクに実際にある中身を表す。
// Entry が示す最新の中身をまだ取り込んでいない間は、Entry.Hash と食い違う。
type Local struct {
	Hash  string `json:"hash"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
}

// Entry は、全 PC で揃える 1 件分の情報を表す。Local、Trash、Seq だけは PC ごとに異なる。
type Entry struct {
	Path      string   `json:"path"`
	Dir       bool     `json:"dir,omitempty"`
	Size      int64    `json:"size"`
	Mtime     int64    `json:"mtime"`
	Hash      string   `json:"hash,omitempty"`
	Hist      []string `json:"hist,omitempty"`
	Origin    Origin   `json:"origin"`
	AddedAt   int64    `json:"addedAt"`
	Ver       int64    `json:"ver"`
	By        Origin   `json:"by"`
	Deleted   bool     `json:"deleted,omitempty"`
	DeletedAt int64    `json:"deletedAt,omitempty"`
	Purged    bool     `json:"purged,omitempty"`

	Local *Local `json:"local,omitempty"`
	Trash bool   `json:"trash,omitempty"`
	Seq   int64  `json:"seq,omitempty"`
}

func (e *Entry) have() bool  { return e.Local != nil && e.Local.Hash == e.Hash }
func (e *Entry) avail() bool { return (!e.Deleted && e.have()) || (e.Deleted && e.Trash) }

func (e *Entry) newerThan(o *Entry) bool {
	if e.Ver != o.Ver {
		return e.Ver > o.Ver
	}
	return e.By.ID > o.By.ID
}

type diskItem struct {
	path  string
	dir   bool
	size  int64
	mtime int64
}

type Store struct {
	mu      sync.Mutex
	dir     string
	root    *os.Root
	self    func() Origin
	onDirty func()
	m       map[string]*Entry
	seq     int64
	prev    map[string]diskItem
	dirty   bool
	scanMu  sync.Mutex
}

func nowMs() int64 { return time.Now().UnixMilli() }

// key は、大文字と小文字、濁点の持ち方が違う同じ名前を 1 つにまとめる。
// Mac と Windows の既定のファイルシステムが大文字と小文字を区別しないため。
func key(p string) string { return strings.ToLower(composeKana(p)) }

func openStore(dir string, self func() Origin, onDirty func()) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, trashDir), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dir, tmpDir), 0o755); err != nil {
		return nil, err
	}
	hideDir(filepath.Join(dir, metaDir))
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	s := &Store{dir: dir, root: root, self: self, onDirty: onDirty, m: map[string]*Entry{}, prev: map[string]diskItem{}}
	b, err := root.ReadFile(indexFile)
	switch {
	case err == nil:
		var saved struct {
			Seq     int64    `json:"seq"`
			Entries []*Entry `json:"entries"`
		}
		if err := json.Unmarshal(b, &saved); err != nil {
			root.Close()
			return nil, fmt.Errorf("共有フォルダの記録を読めません: %w", err)
		}
		s.seq = saved.Seq
		for _, e := range saved.Entries {
			s.m[key(e.Path)] = e
		}
	case !errors.Is(err, fs.ErrNotExist):
		root.Close()
		return nil, err
	}
	if tmps, err := fs.ReadDir(root.FS(), tmpDir); err == nil {
		for _, t := range tmps {
			root.Remove(tmpDir + "/" + t.Name())
		}
	}
	s.dirty = true
	return s, s.Flush()
}

func (s *Store) Close() {
	s.Flush()
	s.root.Close()
}

// Alive は、共有フォルダが元の場所にあるかを返す。
// 外付けディスクを外したときなどに、全件が削除されたと取り違えないために見る。
func (s *Store) Alive() bool {
	a, err := os.Stat(filepath.Join(s.dir, metaDir))
	if err != nil {
		return false
	}
	b, err := s.root.Stat(metaDir)
	return err == nil && os.SameFile(a, b)
}

func (s *Store) Flush() error {
	s.mu.Lock()
	if !s.dirty {
		s.mu.Unlock()
		return nil
	}
	list := make([]*Entry, 0, len(s.m))
	for _, e := range s.m {
		list = append(list, e)
	}
	b, err := json.Marshal(map[string]any{"seq": s.seq, "entries": list})
	s.dirty = false
	s.mu.Unlock()
	if err == nil {
		if !s.Alive() {
			err = errGone
		} else if err = s.root.WriteFile(indexFile+".new", b, 0o600); err == nil {
			err = s.root.Rename(indexFile+".new", indexFile)
		}
	}
	if err != nil {
		s.mu.Lock()
		s.dirty = true
		s.mu.Unlock()
	}
	return err
}

// put は、s.mu を持った状態で呼ぶ。
func (s *Store) put(e *Entry) {
	s.seq++
	e.Seq = s.seq
	s.m[key(e.Path)] = e
	s.dirty = true
	if s.onDirty != nil {
		s.onDirty()
	}
}

func nextVer(old *Entry) int64 {
	v := nowMs()
	if old != nil && old.Ver >= v {
		v = old.Ver + 1
	}
	return v
}

func histOf(old *Entry) []string {
	if old == nil || old.Hash == "" {
		return nil
	}
	h := old.Hist
	if !slices.Contains(h, old.Hash) {
		h = append(slices.Clone(h), old.Hash)
	}
	if len(h) > histMax {
		h = h[len(h)-histMax:]
	}
	return h
}

func (s *Store) Snapshot() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Entry, 0, len(s.m))
	for _, e := range s.m {
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func (s *Store) Since(seq int64) ([]Entry, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Entry
	for _, e := range s.m {
		if e.Seq > seq {
			out = append(out, *e)
		}
	}
	return out, s.seq
}

func (s *Store) Get(p string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.m[key(p)]
	if e == nil {
		return Entry{}, false
	}
	return *e, true
}

// stat は、ディスク上の今の大きさと更新時刻を返す。
func (s *Store) stat(p string) (diskItem, error) {
	fi, err := s.root.Lstat(p)
	if err != nil {
		return diskItem{}, err
	}
	return itemOf(p, fi), nil
}

func itemOf(p string, fi fs.FileInfo) diskItem {
	if fi.IsDir() {
		return diskItem{path: p, dir: true}
	}
	return diskItem{path: p, size: fi.Size(), mtime: fi.ModTime().UnixMilli()}
}

func (d diskItem) is(l *Local) bool {
	return l != nil && (d.dir || (d.size == l.Size && d.mtime == l.Mtime))
}

func (s *Store) hashFile(p string) (string, error) {
	f, err := s.root.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (s *Store) trashFile(p, hash string) error {
	err := s.root.Rename(p, trashDir+"/"+hash)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Scan は、Finder や Explorer で直接行われた変更を取り込む。
func (s *Store) Scan() error {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	if !s.Alive() {
		return errGone
	}
	disk := map[string]diskItem{}
	fs.WalkDir(s.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if p == "." {
			return nil
		}
		if err != nil {
			return fs.SkipDir
		}
		if ignored(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			disk[key(p)] = itemOf(p, fi)
		}
		return nil
	})

	s.mu.Lock()
	var changed []diskItem
	missing := map[string]bool{}
	for k, it := range disk {
		e := s.m[k]
		if e == nil || e.Deleted || e.Dir != it.dir || !it.is(e.Local) || (e.have() && composeKana(it.path) != e.Path) {
			changed = append(changed, it)
		}
	}
	for k, e := range s.m {
		if _, ok := disk[k]; !ok && e.Local != nil && !e.Deleted {
			missing[k] = true
		}
	}
	s.mu.Unlock()
	sort.Slice(changed, func(i, j int) bool { return changed[i].path < changed[j].path })

	next := map[string]diskItem{}
	for _, it := range changed {
		k := key(it.path)
		// 書き込み中のファイルを拾わないよう、2 回続けて同じ大きさと時刻だったものだけを取り込む。
		if !it.dir && s.prev[k] != it {
			next[k] = it
			continue
		}
		hash := ""
		if !it.dir {
			h, err := s.hashFile(it.path)
			if err != nil {
				continue
			}
			hash = h
		}
		s.adopt(it, hash, missing)
	}
	s.prev = next

	if !s.Alive() {
		return errGone
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range missing {
		e := s.m[k]
		if e == nil || e.Local == nil || e.Deleted {
			continue
		}
		if _, err := s.root.Lstat(e.Path); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		n := *e
		n.Local = nil
		// ほかの PC で更新された版を待っている間に消えたものは、削除とみなさず取り直す。
		if e.have() {
			s.tombstone(&n, e, s.self())
		}
		s.put(&n)
	}
	return nil
}

// adopt は、ディスクで見つけた新しい中身を記録に入れる。
func (s *Store) adopt(it diskItem, hash string, missing map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, err := s.stat(it.path); err != nil || cur != it {
		return
	}
	p := composeKana(it.path)
	local := &Local{Hash: hash, Size: it.size, Mtime: it.mtime}
	e := s.m[key(p)]
	if e != nil && !e.Deleted && e.Dir == it.dir {
		if e.Hash == hash {
			n := *e
			n.Local = local
			if n.Path != p {
				n.Path, n.Ver, n.By = p, nextVer(e), s.self()
			}
			s.put(&n)
			return
		}
		if !e.have() {
			s.setAside(it.path, hash, s.self(), s.self(), nowMs(), nextVer(nil))
			if e.Local != nil {
				n := *e
				n.Local = nil
				s.put(&n)
			}
			return
		}
	}
	me := s.self()
	n := &Entry{Path: p, Dir: it.dir, Size: it.size, Mtime: it.mtime, Hash: hash, Hist: histOf(e),
		Origin: me, AddedAt: nowMs(), Ver: nextVer(e), By: me, Local: local}
	// ほかのアプリでの編集では、追加元と追加日時を変えない。
	if e != nil && !e.Deleted && !e.Dir && !it.dir {
		n.Origin, n.AddedAt = e.Origin, e.AddedAt
		s.put(n)
		return
	}
	// 名前の変更と移動は「消えた」と「増えた」に見えるので、中身が同じなら入れた端末を引き継ぐ。
	if !it.dir {
		// 増えた側は 1 回待ってから取り込むため、直前に消えたと記録したものも候補にする。
		for k, o := range s.m {
			justGone := o.Deleted && o.By.ID == me.ID && o.DeletedAt > nowMs()-30_000
			if o.Hash == hash && !o.Dir && (missing[k] || justGone) {
				n.Origin, n.AddedAt = o.Origin, o.AddedAt
				break
			}
		}
	}
	s.put(n)
}

// setAside は、別々に変更された 2 つのうち片方を、別の名前で残す。
// どの PC で行っても同じ名前になるので、残した側が二重に増えない。
func (s *Store) setAside(diskPath, hash string, origin, by Origin, addedAt, ver int64) error {
	base := composeKana(diskPath)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; i < 100; i++ {
		p := fmt.Sprintf("%s (%s の版)%s", stem, cleanName(by.Name), ext)
		if i > 1 {
			p = fmt.Sprintf("%s (%s の版 %d)%s", stem, cleanName(by.Name), i, ext)
		}
		if o := s.m[key(p)]; o != nil && !o.Deleted && o.Hash != hash {
			continue
		}
		if _, err := s.root.Lstat(p); err == nil {
			continue
		}
		if err := s.root.Rename(diskPath, p); err != nil {
			return err
		}
		it, err := s.stat(p)
		if err != nil {
			return err
		}
		s.put(&Entry{Path: p, Size: it.size, Mtime: it.mtime, Hash: hash, Origin: origin, AddedAt: addedAt,
			Ver: ver, By: by, Local: &Local{Hash: hash, Size: it.size, Mtime: it.mtime}})
		return nil
	}
	return errors.New("別名を付けられませんでした")
}

func (s *Store) tombstone(n, old *Entry, by Origin) {
	n.Deleted, n.DeletedAt, n.Purged = true, nowMs(), false
	n.Ver, n.By, n.Hist = nextVer(old), by, histOf(old)
	n.Local = nil
	if n.Hash != "" {
		_, err := s.root.Lstat(trashDir + "/" + n.Hash)
		n.Trash = err == nil
	}
}

// Merge は、ほかの PC の記録を取り込む。中身の取得は Wanted と Place で行う。
// 今は取り込めないものが残ったら false を返し、呼ぶ側は同じ範囲をもう一度渡す。
func (s *Store) Merge(remote []Entry) bool {
	// フォルダは中身より後に消すので、深いものから処理する。
	sort.Slice(remote, func(i, j int) bool { return len(remote[i].Path) > len(remote[j].Path) })
	s.mu.Lock()
	defer s.mu.Unlock()
	done := true
	for i := range remote {
		r := remote[i]
		r.Local, r.Trash, r.Seq = nil, false, 0
		if !validPath(r.Path) || (!r.Dir && !validHash(r.Hash)) {
			continue
		}
		l := s.m[key(r.Path)]
		if l == nil {
			s.put(&r)
			continue
		}
		if !r.newerThan(l) {
			continue
		}
		if !l.Deleted && !r.Deleted && l.Dir != r.Dir {
			continue
		}
		done = s.mergeOne(l, &r) && done
	}
	return done
}

func (s *Store) mergeOne(l, r *Entry) bool {
	onDisk := false
	if l.Local != nil {
		it, err := s.stat(l.Path)
		onDisk = err == nil
		if onDisk && !it.is(l.Local) {
			// まだ取り込んでいない手元の変更がある。次の Scan が取り込んだあとで比べ直す。
			return false
		}
	}
	known := l.Dir || l.Hash == r.Hash || slices.Contains(r.Hist, l.Hash)
	if r.Deleted {
		if !l.Deleted && !known {
			n := *l
			n.Ver, n.By = r.Ver+1, s.self()
			s.put(&n)
			return true
		}
		if onDisk {
			if l.Dir {
				s.removeDir(l.Path)
			} else if err := s.trashFile(l.Path, l.Local.Hash); err != nil {
				return false
			}
		}
		if r.Hash != "" {
			_, err := s.root.Lstat(trashDir + "/" + r.Hash)
			r.Trash = err == nil
		}
		s.put(r)
		return true
	}
	if !l.Deleted && !known && onDisk && l.have() {
		if err := s.setAside(l.Path, l.Hash, l.Origin, l.By, l.AddedAt, l.Ver); err != nil {
			return false
		}
		s.put(r)
		return true
	}
	if !l.Deleted && onDisk {
		if l.Path != r.Path {
			if err := s.root.Rename(l.Path, r.Path); err != nil {
				return false
			}
		}
		r.Local = l.Local
	}
	s.put(r)
	return true
}

func (s *Store) removeDir(p string) {
	for _, junk := range []string{".DS_Store", "desktop.ini", "Thumbs.db"} {
		s.root.Remove(p + "/" + junk)
	}
	s.root.Remove(p)
}

// Wanted は、この PC にまだ取り込んでいないものを小さい順に返す。
func (s *Store) Wanted(all bool) []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Entry
	for _, e := range s.m {
		if !e.Deleted && !e.have() && (all || e.Local != nil) && usableHere(e.Path) {
			out = append(out, *e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Size < out[j].Size })
	return out
}

// Place は、want の中身を r から読んで共有フォルダに置く。
func (s *Store) Place(want Entry, r io.Reader) error {
	if want.Dir {
		s.mu.Lock()
		defer s.mu.Unlock()
		e := s.m[key(want.Path)]
		if e == nil || e.Deleted {
			return nil
		}
		if err := s.root.MkdirAll(e.Path, 0o755); err != nil {
			return err
		}
		n := *e
		n.Local = &Local{}
		s.put(&n)
		return nil
	}
	tmp, hash, _, err := s.writeTmp(r)
	if err != nil {
		return err
	}
	defer s.root.Remove(tmp)
	if hash != want.Hash {
		return errors.New("受け取った中身が元と一致しません")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.m[key(want.Path)]
	if e == nil || e.Deleted || e.Hash != hash {
		return nil
	}
	if it, err := s.stat(e.Path); err == nil && !it.is(e.Local) {
		return errors.New("手元の変更を先に取り込みます")
	}
	if err := s.commitTmp(tmp, e.Path, e.Mtime); err != nil {
		return err
	}
	it, err := s.stat(e.Path)
	if err != nil {
		return err
	}
	n := *e
	n.Local = &Local{Hash: hash, Size: it.size, Mtime: it.mtime}
	s.put(&n)
	return nil
}

func (s *Store) writeTmp(r io.Reader) (name, hash string, size int64, err error) {
	if !s.Alive() {
		return "", "", 0, errGone
	}
	name = tmpDir + "/" + randID(12)
	f, err := s.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", "", 0, err
	}
	h := sha256.New()
	size, err = io.Copy(io.MultiWriter(f, h), r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		s.root.Remove(name)
		return "", "", 0, err
	}
	return name, hex.EncodeToString(h.Sum(nil)), size, nil
}

func (s *Store) commitTmp(tmp, p string, mtime int64) error {
	if d := path.Dir(p); d != "." {
		if err := s.root.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	if mtime > 0 {
		t := time.UnixMilli(mtime)
		s.root.Chtimes(tmp, t, t)
	}
	return s.root.Rename(tmp, p)
}

// Add は、画面から送られたファイルを入れる。
// 同じ名前で中身が違うものがあれば番号を付け、中身も同じなら何もしない。
func (s *Store) Add(dir, name string, mtime, size int64, by Origin, r io.Reader) (string, error) {
	name = cleanName(name)
	p := path.Join(dir, name)
	if !validPath(p) {
		return "", errBadPath
	}
	tmp, hash, n, err := s.writeTmp(r)
	if err != nil {
		return "", err
	}
	defer s.root.Remove(tmp)
	if size >= 0 && n != size {
		return "", errors.New("接続が切れました")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ext := path.Ext(p)
	stem := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		e := s.m[key(p)]
		_, derr := s.root.Lstat(p)
		if e != nil && !e.Deleted && e.Hash == hash && e.have() {
			return e.Path, nil
		}
		if (e == nil || e.Deleted) && errors.Is(derr, fs.ErrNotExist) {
			break
		}
		p = fmt.Sprintf("%s (%d)%s", stem, i, ext)
	}
	if err := s.commitTmp(tmp, p, mtime); err != nil {
		return "", err
	}
	it, err := s.stat(p)
	if err != nil {
		return "", err
	}
	old := s.m[key(p)]
	s.put(&Entry{Path: p, Size: it.size, Mtime: it.mtime, Hash: hash, Hist: histOf(old), Origin: by, AddedAt: nowMs(),
		Ver: nextVer(old), By: by, Local: &Local{Hash: hash, Size: it.size, Mtime: it.mtime}})
	return p, nil
}

func (s *Store) Mkdir(p string, by Origin) error {
	p = composeKana(p)
	if !validPath(p) || cleanName(path.Base(p)) != path.Base(p) {
		return errBadPath
	}
	if !s.Alive() {
		return errGone
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.m[key(p)]
	if old != nil && !old.Deleted {
		return errors.New("同じ名前の項目がすでにあります")
	}
	if err := s.root.MkdirAll(p, 0o755); err != nil {
		return err
	}
	s.put(&Entry{Path: p, Dir: true, Origin: by, AddedAt: nowMs(), Ver: nextVer(old), By: by, Local: &Local{}})
	return nil
}

// Write は、画面で編集した文章を保存し、新しい中身のハッシュを返す。
// 開いたときの中身（base）から変わっていたら、ほかの人の変更を消さないよう errStale を返す。
func (s *Store) Write(p, base string, body []byte, by Origin) (string, error) {
	tmp, hash, _, err := s.writeTmp(bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	defer s.root.Remove(tmp)
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.m[key(p)]
	if e == nil || e.Deleted || e.Dir {
		return "", errNotFound
	}
	if e.Hash == hash {
		return hash, nil
	}
	if e.Hash != base {
		return "", errStale
	}
	// 別のアプリが保存した直後で、まだ取り込んでいない変更も上書きしない。
	if it, err := s.stat(e.Path); err == nil && !it.is(e.Local) {
		return "", errStale
	}
	if err := s.commitTmp(tmp, e.Path, nowMs()); err != nil {
		return "", err
	}
	it, err := s.stat(e.Path)
	if err != nil {
		return "", err
	}
	n := *e
	n.Hash, n.Size, n.Mtime, n.Hist = hash, it.size, it.mtime, histOf(e)
	n.Ver, n.By = nextVer(e), by
	n.Local = &Local{Hash: hash, Size: it.size, Mtime: it.mtime}
	s.put(&n)
	return hash, nil
}

// Move は、名前の変更と移動を行う。フォルダは中身ごと動かす。
// ほかの PC には「古い名前を消した」と「新しい名前を足した」として伝わり、中身は手元から移すので送り直さない。
func (s *Store) Move(from, to string, by Origin) error {
	to = composeKana(to)
	if !validPath(to) || cleanName(path.Base(to)) != path.Base(to) {
		return errBadPath
	}
	if !s.Alive() {
		return errGone
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	kf, kt := key(from), key(to)
	top := s.m[kf]
	if top == nil || top.Deleted {
		return errNotFound
	}
	if top.Path == to {
		return nil
	}
	if strings.HasPrefix(kt, kf+"/") {
		return errors.New("フォルダをその中に移動することはできません")
	}
	if d := path.Dir(to); d != "." {
		if e := s.m[key(d)]; e == nil || e.Deleted || !e.Dir {
			return errors.New("移動先のフォルダが見つかりません")
		}
	}
	if kf != kt {
		_, err := s.root.Lstat(to)
		if e := s.m[kt]; (e != nil && !e.Deleted) || !errors.Is(err, fs.ErrNotExist) {
			return errors.New("同じ名前の項目がすでにあります")
		}
	}
	var list []*Entry
	for k, e := range s.m {
		if e.Deleted || (k != kf && !strings.HasPrefix(k, kf+"/")) {
			continue
		}
		// 手元に最新の中身が無いまま動かすと、唯一の中身を失うことがある。
		if !e.have() && !(e.Dir && e.Local != nil) {
			return errors.New("同期が終わっていない項目があります。完了してからもう一度お試しください")
		}
		if it, err := s.stat(e.Path); err != nil || !it.is(e.Local) {
			return errors.New("変更を反映しています。少し待ってからもう一度お試しください")
		}
		list = append(list, e)
	}
	if err := s.root.Rename(top.Path, to); err != nil {
		return fmt.Errorf("「%s」を変更できません。ほかのアプリで開いていないか確認してください", path.Base(top.Path))
	}
	for _, e := range list {
		p := to + e.Path[len(top.Path):]
		n := *e
		n.Path, n.By = p, by
		if kf == kt {
			n.Ver = nextVer(e)
			s.put(&n)
			continue
		}
		at := s.m[key(p)]
		n.Ver, n.Hist, n.Seq = nextVer(at), histOf(at), 0
		s.put(&n)
		// 中身は新しい名前で残っているので、ゴミ箱には出さない。
		old := *e
		s.tombstone(&old, e, by)
		old.Purged, old.Trash = true, false
		s.put(&old)
	}
	return nil
}

// Delete は、ファイルをゴミ箱へ移し、削除したことを記録する。フォルダは中身ごと消す。
func (s *Store) Delete(paths []string, by Origin) error {
	if !s.Alive() {
		return errGone
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	targets := map[string]*Entry{}
	for _, p := range paths {
		k := key(p)
		for kk, e := range s.m {
			if !e.Deleted && (kk == k || strings.HasPrefix(kk, k+"/")) {
				targets[kk] = e
			}
		}
	}
	if len(targets) == 0 {
		return errNotFound
	}
	list := make([]*Entry, 0, len(targets))
	for _, e := range targets {
		list = append(list, e)
	}
	sort.Slice(list, func(i, j int) bool { return len(list[i].Path) > len(list[j].Path) })
	for _, e := range list {
		n := *e
		if e.Dir {
			s.removeDir(e.Path)
		} else if e.Local != nil {
			if it, err := s.stat(e.Path); err == nil {
				h := e.Local.Hash
				if !it.is(e.Local) {
					if h, err = s.hashFile(e.Path); err != nil {
						return err
					}
					n.Hist, n.Hash, n.Size, n.Mtime = histOf(e), h, it.size, it.mtime
				}
				if err := s.trashFile(e.Path, h); err != nil {
					return fmt.Errorf("「%s」を削除できません。ほかのアプリで開いていないか確認してください", path.Base(e.Path))
				}
			}
		}
		hist := n.Hist
		s.tombstone(&n, e, by)
		for _, h := range hist {
			if !slices.Contains(n.Hist, h) {
				n.Hist = append(n.Hist, h)
			}
		}
		s.put(&n)
	}
	return nil
}

// Restore は、ゴミ箱の中身を元の場所へ戻す。中身がこの PC に無いときは open で取り寄せる。
func (s *Store) Restore(p string, by Origin, open func(hash string) (io.ReadCloser, error)) error {
	e, ok := s.Get(p)
	if !ok || !e.Deleted || e.Dir || e.Purged {
		return errNotFound
	}
	rc, err := open(e.Hash)
	if err != nil {
		return err
	}
	defer rc.Close()
	tmp, hash, _, err := s.writeTmp(rc)
	if err != nil {
		return err
	}
	defer s.root.Remove(tmp)
	if hash != e.Hash {
		return errors.New("受け取った中身が元と一致しません")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.m[key(p)]
	if cur == nil || !cur.Deleted {
		return errors.New("同じ名前の項目がすでにあります")
	}
	if _, err := s.root.Lstat(cur.Path); err == nil {
		return errors.New("同じ名前の項目がすでにあります")
	}
	if err := s.commitTmp(tmp, cur.Path, cur.Mtime); err != nil {
		return err
	}
	it, err := s.stat(cur.Path)
	if err != nil {
		return err
	}
	n := *cur
	n.Deleted, n.DeletedAt, n.Trash = false, 0, false
	n.Ver, n.By, n.Hist = nextVer(cur), by, histOf(cur)
	n.Local = &Local{Hash: hash, Size: it.size, Mtime: it.mtime}
	s.put(&n)
	return nil
}

// Purge は、ゴミ箱を空にしたことを記録する。実際に消すのは各 PC の SweepTrash が行う。
func (s *Store) Purge(by Origin) {
	s.mu.Lock()
	for _, e := range s.m {
		if e.Deleted && !e.Purged {
			n := *e
			n.Purged, n.Ver, n.By = true, nextVer(e), by
			s.put(&n)
		}
	}
	s.mu.Unlock()
	s.SweepTrash()
}

// SweepTrash は、期限を過ぎたものと、空にすると決めたものをゴミ箱から消す。
func (s *Store) SweepTrash() {
	if !s.Alive() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	keep := map[string]bool{}
	limit := time.Now().Add(-trashKeep).UnixMilli()
	for _, e := range s.m {
		if e.Deleted && !e.Purged && e.DeletedAt > limit {
			keep[e.Hash] = true
		}
		// 名前の変更を受け取った直後は、新しい名前に置く前の中身がゴミ箱にある。
		if !e.Deleted && !e.Dir && !e.have() {
			keep[e.Hash] = true
		}
	}
	items, err := fs.ReadDir(s.root.FS(), trashDir)
	if err != nil {
		return
	}
	for _, it := range items {
		if !keep[it.Name()] {
			s.root.Remove(trashDir + "/" + it.Name())
		}
	}
	for _, e := range s.m {
		if e.Trash && !keep[e.Hash] {
			n := *e
			n.Trash = false
			s.put(&n)
		}
	}
}

// Open は、ハッシュが一致する中身を、共有フォルダかゴミ箱から開く。
func (s *Store) Open(hash string) (*os.File, error) {
	if !validHash(hash) {
		return nil, errNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.m {
		if e.Dir || e.Local == nil || e.Local.Hash != hash {
			continue
		}
		if it, err := s.stat(e.Path); err == nil && it.is(e.Local) {
			return s.root.Open(e.Path)
		}
	}
	f, err := s.root.Open(trashDir + "/" + hash)
	if err != nil {
		return nil, errNotFound
	}
	return f, nil
}

// Forget は、共有フォルダを作り直したときに、手元に何も無い状態へ戻す。
func (s *Store) Forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.m {
		n := *e
		n.Local, n.Trash = nil, false
		s.put(&n)
	}
}
