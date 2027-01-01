package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"time"

	"localdesk/internal/ids"
	"localdesk/internal/names"
)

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

// aside は、動かす途中のファイルを置く名前を返す。途中で電源が切れても、ゴミ箱と同じ期間は残る。
func aside() string { return fmt.Sprintf("%s/%s%d-%s", TrashDir, LeftPrefix, NowMs(), ids.New(6)) }

// take は、p を to へ動かす。was は、動かす直前に確かめた中身を表す。
// 確かめてから動かすまでの間にほかのアプリが保存していたら、その中身を元に戻して ErrLocalFirst を返す。
func (s *Store) take(p, to string, was *Local) error {
	if s.onMove != nil {
		s.onMove(p)
	}
	tmp := aside()
	if err := s.root.Rename(p, tmp); err != nil {
		return err
	}
	if it, err := s.stat(tmp); err == nil && !it.is(was) {
		if err := s.putBack(tmp, p); err != nil {
			return err
		}
		return ErrLocalFirst
	}
	if err := s.root.Rename(tmp, to); err != nil {
		s.putBack(tmp, p)
		return err
	}
	return nil
}

// putBack は、tmp を p へ戻す。p がふさがっていれば番号を付ける。次の Scan が取り込む。
func (s *Store) putBack(tmp, p string) error {
	to := p
	for i := 2; i < 1000; i++ {
		if _, err := s.root.Lstat(to); errors.Is(err, fs.ErrNotExist) {
			return s.root.Rename(tmp, to)
		}
		to = names.Numbered(p, i)
	}
	return ErrExists
}

// replace は、p を tmp の中身に置き換える。was は、直前に確かめた今の中身で、無ければ nil を渡す。
// 置き換える間にほかのアプリが保存していたら、その中身を番号付きの名前で残す。
func (s *Store) replace(tmp, p string, mtime int64, was *Local) error {
	old := ""
	if was != nil {
		// 名前をもう 1 つ付けておけば、置き換えたあとでも前の中身を確かめられる。できない種類のディスクでは省く。
		if old = aside(); s.root.Link(p, old) != nil {
			old = ""
		}
	}
	if s.onMove != nil {
		s.onMove(p)
	}
	if err := s.commitTmp(tmp, p, mtime); err != nil {
		if old != "" {
			s.root.Remove(old)
		}
		return err
	}
	if old == "" {
		return nil
	}
	if it, err := s.stat(old); err == nil && !it.is(was) {
		return s.putBack(old, p)
	}
	s.root.Remove(old)
	return nil
}

func (s *Store) trashFile(p, hash string, was *Local) error {
	err := s.take(p, TrashDir+"/"+hash, was)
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
		return ErrGone
	}
	disk := map[string]diskItem{}
	fs.WalkDir(s.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if p == "." {
			return nil
		}
		if err != nil {
			return fs.SkipDir
		}
		if names.Ignored(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			disk[Key(p)] = itemOf(p, fi)
		}
		return nil
	})

	s.mu.Lock()
	var changed []diskItem
	missing := map[string]bool{}
	for k, it := range disk {
		e := s.m[k]
		if e == nil || e.Deleted || e.Dir != it.dir || !it.is(e.Local) || (e.Have() && names.Compose(it.path) != e.Path) {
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
		k := Key(it.path)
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
		return ErrGone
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
		if e.Have() {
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
	p := names.Compose(it.path)
	if p != it.path {
		// Mac は分かれた文字と 1 文字を同じ名前として扱うが、Windows では別なので、実物の名前もそろえる。
		if _, err := s.root.Lstat(p); errors.Is(err, fs.ErrNotExist) {
			if s.root.Rename(it.path, p) != nil {
				return
			}
			it.path = p
		}
	}
	local := &Local{Hash: hash, Size: it.size, Mtime: it.mtime}
	e := s.m[Key(p)]
	if e != nil && !e.Deleted && e.Dir == it.dir {
		if e.Hash == hash {
			n := *e
			n.Local = local
			if n.Path != p {
				n.Path, n.Ver, n.Vers, n.By = p, nextVer(e), versOf(e), s.self()
			}
			s.put(&n)
			return
		}
		if !e.Have() {
			if s.setAside(it.path, local, s.self(), s.self(), NowMs(), nextVer(nil)) != nil {
				return
			}
			if e.Local != nil {
				n := *e
				n.Local = nil
				s.put(&n)
			}
			return
		}
	}
	me := s.self()
	n := &Entry{Path: p, Dir: it.dir, Size: it.size, Mtime: it.mtime, Hash: hash, Hist: histOf(e), Vers: versOf(e),
		Origin: me, AddedAt: NowMs(), Ver: nextVer(e), By: me, Local: local}
	// ほかのアプリでの編集では、追加元と追加日時を変えない。
	if e != nil && !e.Deleted && !e.Dir && !it.dir {
		n.Origin, n.AddedAt = e.Origin, e.AddedAt
		s.put(n)
		return
	}
	if e != nil && !e.Deleted && it.dir && !e.Have() {
		// 届いていないファイルと同じ名前のフォルダは、別々に作られたもの。置き換えたと記録すると、ほかの PC がファイルを捨ててしまう。
		n.Hist, n.Vers = e.Hist, e.Vers
	}
	s.spare(p, hash)
	// 名前の変更と移動は「消えた」と「増えた」に見えるので、中身が同じなら入れた端末を引き継ぐ。
	if !it.dir {
		// 増えた側は 1 回待ってから取り込むため、直前に消えたと記録したものも候補にする。
		for k, o := range s.m {
			justGone := o.Deleted && o.By.ID == me.ID && o.DeletedAt > NowMs()-30_000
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
func (s *Store) setAside(diskPath string, was *Local, origin, by Origin, addedAt, ver int64) error {
	hash := was.Hash
	base := names.Compose(diskPath)
	for i := 1; i < 100; i++ {
		p := names.WithSuffix(base, fmt.Sprintf(" (%s)", names.Clean(by.Name)))
		if i > 1 {
			p = names.WithSuffix(base, fmt.Sprintf(" (%s %d)", names.Clean(by.Name), i))
		}
		if o := s.m[Key(p)]; o != nil && !o.Deleted && o.Hash != hash {
			continue
		}
		if _, err := s.root.Lstat(p); err == nil {
			continue
		}
		if err := s.take(diskPath, p, was); err != nil {
			return err
		}
		it, err := s.stat(p)
		if err != nil {
			return err
		}
		// 前に消した名前を使うときは、その削除より新しくしないと、ほかの PC が消してしまう。
		s.spare(p, hash)
		o := s.m[Key(p)]
		if o != nil {
			ver = max(ver, o.Ver+1)
		}
		s.put(&Entry{Path: p, Size: it.size, Mtime: it.mtime, Hash: hash, Hist: histOf(o), Vers: versOf(o), Origin: origin, AddedAt: addedAt,
			Ver: ver, By: by, Local: &Local{Hash: hash, Size: it.size, Mtime: it.mtime}})
		return nil
	}
	return errors.New("別名を付けられませんでした")
}

// spare は、同じ名前で新しいものを置く前に、ゴミ箱にある古い方の記録を別の名前へ移す。
// 記録は名前ごとに 1 つなので、移さないと古い方を復元できなくなる。
func (s *Store) spare(p, hash string) {
	e := s.m[Key(p)]
	limit := time.Now().Add(-TrashKeep).UnixMilli()
	if e == nil || !e.Deleted || e.Dir || e.Purged || e.Hash == hash || e.DeletedAt < limit {
		return
	}
	for _, o := range s.m {
		if o != e && o.Deleted && !o.Dir && !o.Purged && o.Hash == e.Hash && o.DeletedAt >= limit {
			return // 同じ中身が、別の名前でゴミ箱に残っている。
		}
	}
	for i := 2; i < 1000; i++ {
		to := names.Numbered(e.Path, i)
		o := s.m[Key(to)]
		if o != nil && (!o.Deleted || (!o.Dir && !o.Purged && o.DeletedAt >= limit)) {
			continue
		}
		if _, err := s.root.Lstat(to); err == nil {
			continue
		}
		n := *e
		n.Path, n.Ver, n.Hist, n.Vers, n.Seq = to, nextVer(o), histOf(o), versOf(o), 0
		s.put(&n)
		return
	}
}

// retire は、置き換えられるファイルをゴミ箱へ移す。続けて spare を呼び、記録も残す。
func (s *Store) retire(e *Entry, by Origin) error {
	if it, err := s.stat(e.Path); err == nil {
		if !it.is(e.Local) {
			return ErrStale
		}
		if err := s.trashFile(e.Path, e.Local.Hash, e.Local); err != nil {
			return err
		}
	}
	n := *e
	s.tombstone(&n, e, by)
	s.put(&n)
	return nil
}

// checkParent は、p の途中にファイルがあってフォルダを作れないときに、その名前を知らせる。
func (s *Store) checkParent(p string) error {
	for d := path.Dir(p); d != "."; d = path.Dir(d) {
		fi, err := s.root.Lstat(d)
		if e := s.m[Key(d)]; (e != nil && !e.Deleted && !e.Dir) || (err == nil && !fi.IsDir()) {
			return fmt.Errorf("「%s」という名前のファイルがあるため、同じ名前のフォルダを作れません", path.Base(d))
		}
	}
	return nil
}

func (s *Store) tombstone(n, old *Entry, by Origin) {
	n.Deleted, n.DeletedAt, n.Purged = true, NowMs(), false
	n.Ver, n.By, n.Hist, n.Vers = nextVer(old), by, histOf(old), versOf(old)
	n.Local = nil
	if n.Hash != "" {
		_, err := s.root.Lstat(TrashDir + "/" + n.Hash)
		n.Trash = err == nil
	}
}
