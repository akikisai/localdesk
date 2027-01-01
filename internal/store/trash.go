package store

import (
	"errors"
	"io"
	"io/fs"
	"strconv"
	"strings"
	"time"
)

// Restore は、ゴミ箱の中身を元の場所へ戻す。中身がこの PC に無いときは open で取り寄せる。
func (s *Store) Restore(p string, by Origin, open func(hash string) (io.ReadCloser, error)) error {
	e, ok := s.Get(p)
	if !ok || !e.Deleted || e.Dir || e.Purged {
		return ErrNotFound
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
	cur := s.m[Key(p)]
	if cur == nil || !cur.Deleted {
		return ErrExists
	}
	if cur.Hash != hash || cur.Purged {
		return ErrNotFound
	}
	if _, err := s.root.Lstat(cur.Path); err == nil {
		return ErrExists
	}
	if err := s.checkParent(cur.Path); err != nil {
		return err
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
	n.Ver, n.By, n.Hist, n.Vers = nextVer(cur), by, histOf(cur), versOf(cur)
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
			n.Purged, n.Ver, n.Vers, n.By = true, nextVer(e), versOf(e), by
			s.put(&n)
		}
	}
	if items, err := fs.ReadDir(s.root.FS(), TrashDir); err == nil {
		for _, it := range items {
			if strings.HasPrefix(it.Name(), LeftPrefix) {
				s.root.RemoveAll(TrashDir + "/" + it.Name())
			}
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
	limit := time.Now().Add(-TrashKeep).UnixMilli()
	for _, e := range s.m {
		if e.Deleted && !e.Purged && e.DeletedAt > limit {
			keep[e.Hash] = true
		}
		// 名前の変更を受け取った直後は、新しい名前に置く前の中身がゴミ箱にある。
		if !e.Deleted && !e.Dir && !e.Have() {
			keep[e.Hash] = true
		}
	}
	items, err := fs.ReadDir(s.root.FS(), TrashDir)
	if err != nil {
		return
	}
	for _, it := range items {
		if rest, ok := strings.CutPrefix(it.Name(), LeftPrefix); ok {
			at, _, _ := strings.Cut(rest, "-")
			if ms, err := strconv.ParseInt(at, 10, 64); err != nil || ms < limit {
				s.root.RemoveAll(TrashDir + "/" + it.Name())
			}
			continue
		}
		if !keep[it.Name()] {
			s.root.Remove(TrashDir + "/" + it.Name())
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
