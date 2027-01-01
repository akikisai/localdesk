package store

import (
	"errors"
	"io"
	"io/fs"
	"sort"

	"localdesk/internal/ids"
	"localdesk/internal/names"
)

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
		if !names.ValidPath(r.Path) || (!r.Dir && !ids.ValidHash(r.Hash)) {
			continue
		}
		l := s.m[Key(r.Path)]
		if l == nil {
			if r.Deleted && !r.Dir {
				_, err := s.root.Lstat(TrashDir + "/" + r.Hash)
				r.Trash = err == nil
			}
			s.put(&r)
			continue
		}
		if !l.Deleted && !r.Deleted && l.Dir != r.Dir {
			done = s.mergeKinds(l, &r, done) && done
			continue
		}
		if !r.newerThan(l) {
			continue
		}
		if l.Deleted && !r.knows(l) {
			// 相手が知らないうちに消していたもの。上書きせず、別の名前でゴミ箱に残す。
			s.spare(l.Path, r.Hash)
		}
		done = s.mergeOne(l, &r) && done
	}
	return done
}

// mergeKinds は、同じ名前のファイルとフォルダがあるときに、どちらを残すかを決める。
// 片方がもう片方を消して作り直したものなら新しい方に従い、別々に作られたものならフォルダを残してファイルに別名を付ける。
func (s *Store) mergeKinds(l, r *Entry, ready bool) bool {
	if l.replaces(r) {
		return true
	}
	if l.Dir {
		if !r.replaces(l) {
			return true
		}
		if !ready {
			return false
		}
		s.removeDir(l.Path)
		if _, err := s.root.Lstat(l.Path); err == nil {
			// 中に新しいファイルが増えていたので、フォルダを残す。
			n := *l
			n.Ver, n.Vers, n.By = r.Ver+1, versOf(l), s.self()
			s.put(&n)
			return true
		}
		s.put(r)
		return true
	}
	if it, err := s.stat(l.Path); err == nil {
		switch {
		case !it.is(l.Local) || !l.Have():
			return false
		case r.replaces(l):
			err = s.trashFile(l.Path, l.Hash, l.Local)
		default:
			err = s.setAside(l.Path, l.Local, l.Origin, l.By, l.AddedAt, l.Ver)
		}
		if err != nil {
			return false
		}
	}
	s.put(r)
	return true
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
	known := l.Dir || l.Hash == r.Hash || r.knows(l)
	if r.Deleted {
		if !l.Deleted && !known {
			n := *l
			n.Ver, n.Vers, n.By = r.Ver+1, versOf(l), s.self()
			s.put(&n)
			return true
		}
		if onDisk {
			if l.Dir {
				s.removeDir(l.Path)
			} else if err := s.trashFile(l.Path, l.Local.Hash, l.Local); err != nil {
				return false
			}
		}
		if r.Hash != "" {
			_, err := s.root.Lstat(TrashDir + "/" + r.Hash)
			r.Trash = err == nil
		}
		s.put(r)
		return true
	}
	if !l.Deleted && !known && onDisk && l.Have() {
		if err := s.setAside(l.Path, l.Local, l.Origin, l.By, l.AddedAt, l.Ver); err != nil {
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
	if err := s.root.Remove(p); err == nil || errors.Is(err, fs.ErrNotExist) || !s.onlyHidden(p) {
		return
	}
	// 共有していない隠しファイルだけが残ると、フォルダが消えずに一覧へ戻ってくる。
	// 利用者には見えていない中身なので、すぐには消さず、ゴミ箱と同じ期間だけ取っておく。
	s.root.Rename(p, aside())
}

const LeftPrefix = "left-"

func (s *Store) onlyHidden(p string) bool {
	ok := true
	fs.WalkDir(s.root.FS(), p, func(q string, d fs.DirEntry, err error) error {
		if err != nil {
			ok = false
			return fs.SkipAll
		}
		if q == p || !names.Ignored(d.Name()) && (d.IsDir() || !d.Type().IsRegular()) {
			return nil
		}
		if !names.Ignored(d.Name()) {
			ok = false
			return fs.SkipAll
		}
		if d.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
	return ok
}

// Wanted は、この PC にまだ取り込んでいないものを小さい順に返す。
func (s *Store) Wanted(all bool) []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Entry
	for _, e := range s.m {
		if !e.Deleted && !e.Have() && (all || e.Local != nil) && names.Usable(e.Path) {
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
		e := s.m[Key(want.Path)]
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
	e := s.m[Key(want.Path)]
	if e == nil || e.Deleted || e.Hash != hash {
		return nil
	}
	var was *Local
	if it, err := s.stat(e.Path); err == nil && !it.is(e.Local) {
		return ErrLocalFirst
	} else if err == nil && !s.inTrash(e.Local.Hash) {
		was = e.Local
	} else if err == nil {
		// 置き換えられた古い中身は、この PC のゴミ箱にも残す。
		if err := s.trashFile(e.Path, e.Local.Hash, e.Local); err != nil {
			return err
		}
		for _, o := range s.m {
			if o.Deleted && !o.Dir && !o.Purged && o.Hash == e.Local.Hash && !o.Trash {
				n := *o
				n.Trash = true
				s.put(&n)
			}
		}
	}
	if err := s.replace(tmp, e.Path, e.Mtime, was); err != nil {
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

func (s *Store) inTrash(hash string) bool {
	for _, e := range s.m {
		if e.Deleted && !e.Dir && !e.Purged && e.Hash == hash {
			return true
		}
	}
	return false
}
