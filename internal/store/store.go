// Package store は、共有フォルダの中身と記録を持ち、変更の取り込み、併合、ゴミ箱を受け持つ。
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"localdesk/internal/ids"
	"localdesk/internal/names"
	"localdesk/internal/platform"
)

const (
	MetaDir   = ".localdesk"
	TrashDir  = MetaDir + "/trash"
	tmpDir    = MetaDir + "/tmp"
	IndexFile = MetaDir + "/index.json"

	TrashKeep = 7 * 24 * time.Hour
	histMax   = 30
)

var (
	ErrGone       = errors.New("共有フォルダが見つかりません")
	errBadPath    = errors.New("この名前は使用できません。先頭のドットや、: / \\ * ? などの記号は使えません")
	ErrStale      = errors.New("ほかのデバイスで更新されています")
	ErrNotFound   = errors.New("ファイルが見つかりません")
	ErrLocalFirst = errors.New("手元の変更を先に取り込みます")
	ErrExists     = errors.New("同じ名前の項目がすでにあります")
	errHidden     = errors.New("名前がドットで始まるファイルと、OS や作成中の一時ファイルは共有できません")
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
	Vers      []int64  `json:"vers,omitempty"`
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

func (e *Entry) Have() bool { return e.Local != nil && e.Local.Hash == e.Hash }

func (e *Entry) Avail() bool { return (!e.Deleted && e.Have()) || (e.Deleted && e.Trash) }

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
	Dir     string
	root    *os.Root
	self    func() Origin
	onDirty func()
	onMove  func(p string) // テストで、ファイルを動かす直前に割り込むため
	m       map[string]*Entry
	seq     int64
	prev    map[string]diskItem
	dirty   bool
	scanMu  sync.Mutex
}

func NowMs() int64 { return time.Now().UnixMilli() }

// Key は、大文字と小文字、濁点の持ち方が違う同じ名前を 1 つにまとめる。
// Mac と Windows の既定のファイルシステムが大文字と小文字を区別しないため。
func Key(p string) string { return strings.ToLower(names.Compose(p)) }

func Open(dir string, self func() Origin, onDirty func()) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, TrashDir), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dir, tmpDir), 0o755); err != nil {
		return nil, err
	}
	platform.HideDir(filepath.Join(dir, MetaDir))
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	s := &Store{Dir: dir, root: root, self: self, onDirty: onDirty, m: map[string]*Entry{}, prev: map[string]diskItem{}}
	b, err := root.ReadFile(IndexFile)
	switch {
	case err == nil:
		var saved struct {
			Seq     int64    `json:"seq"`
			Entries []*Entry `json:"entries"`
		}
		if err := json.Unmarshal(b, &saved); err != nil {
			// 電源断などで記録が壊れても、ファイルは残っている。記録を脇に置き、フォルダの中身から作り直す。
			log.Println("共有フォルダの記録を作り直します:", err)
			if err := root.Rename(IndexFile, fmt.Sprintf("%s.broken-%d", IndexFile, NowMs())); err != nil {
				root.Close()
				return nil, err
			}
			break
		}
		s.seq = saved.Seq
		for _, e := range saved.Entries {
			if e == nil || !names.ValidPath(e.Path) {
				continue
			}
			if o := s.m[Key(e.Path)]; o == nil || e.newerThan(o) {
				s.m[Key(e.Path)] = e
			}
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

// Release は、記録を書かずに閉じる。共有フォルダが見えなくなったときと、場所を移したあとに使う。
func (s *Store) Release() { s.root.Close() }

// Pause は、フォルダの取り込みを止める。戻り値を呼ぶと再開する。
func (s *Store) Pause() func() {
	s.scanMu.Lock()
	return s.scanMu.Unlock
}

// Alive は、共有フォルダが元の場所にあるかを返す。
// 外付けディスクを外したときなどに、全件が削除されたと取り違えないために見る。
func (s *Store) Alive() bool {
	a, err := os.Stat(filepath.Join(s.Dir, MetaDir))
	if err != nil {
		return false
	}
	b, err := s.root.Stat(MetaDir)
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
			err = ErrGone
		} else if err = s.writeSync(IndexFile+".new", b); err == nil {
			err = s.root.Rename(IndexFile+".new", IndexFile)
		}
	}
	if err != nil {
		s.mu.Lock()
		s.dirty = true
		s.mu.Unlock()
	}
	return err
}

// writeSync は、電源が急に切れても空のファイルが残らないよう、書き切ってから返す。
func (s *Store) writeSync(p string, b []byte) error {
	f, err := s.root.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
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
	return err
}

// put は、s.mu を持った状態で呼ぶ。
func (s *Store) put(e *Entry) {
	s.seq++
	e.Seq = s.seq
	s.m[Key(e.Path)] = e
	s.dirty = true
	if s.onDirty != nil {
		s.onDirty()
	}
}

func nextVer(old *Entry) int64 {
	v := NowMs()
	if old != nil && old.Ver >= v {
		v = old.Ver + 1
	}
	return v
}

// tag は、履歴に残す目印を返す。フォルダには中身のハッシュが無いので、決まった文字にする。
func (e *Entry) tag() string {
	if e.Dir {
		return "dir"
	}
	return e.Hash
}

// replaces は、e が o を知ったうえで置き換えたものかを返す。違うなら、別々に作られたもの同士である。
func (e *Entry) replaces(o *Entry) bool {
	return e.newerThan(o) && e.knows(o)
}

// knows は、o が e の前の版かを返す。
// 中身の目印だけで見ると、A、B、A と元に戻した今の A まで前の版と取り違えて消してしまうので、版の番号も見る。
// 1.0.0 の PC は番号を残さない。番号の記録より前の版は、目印だけで判断する。
func (e *Entry) knows(o *Entry) bool {
	if !slices.Contains(e.Hist, o.tag()) {
		return false
	}
	return len(e.Vers) == 0 || o.Ver < e.Vers[0] || slices.Contains(e.Vers, o.Ver)
}

func versOf(old *Entry) []int64 {
	if old == nil {
		return nil
	}
	v := append(slices.Clone(old.Vers), old.Ver)
	return v[max(0, len(v)-histMax):]
}

func histOf(old *Entry) []string {
	if old == nil || old.tag() == "" {
		return nil
	}
	h := slices.DeleteFunc(slices.Clone(old.Hist), func(t string) bool { return t == old.tag() })
	h = append(h, old.tag())
	return h[max(0, len(h)-histMax):]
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
	e := s.m[Key(p)]
	if e == nil {
		return Entry{}, false
	}
	return *e, true
}

// Open は、ハッシュが一致する中身を、共有フォルダかゴミ箱から開く。
func (s *Store) Open(hash string) (*os.File, error) {
	if !ids.ValidHash(hash) {
		return nil, ErrNotFound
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
	f, err := s.root.Open(TrashDir + "/" + hash)
	if err != nil {
		return nil, ErrNotFound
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
