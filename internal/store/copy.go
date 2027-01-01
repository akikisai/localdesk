package store

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"time"
)

// CopyTo は、共有フォルダの中身と記録を dir へ写す。Pause で取り込みを止めてから呼ぶ。
func (s *Store) CopyTo(dir string) error {
	if !s.Alive() {
		return ErrGone
	}
	if err := s.Flush(); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, MetaDir)); err == nil {
		return errors.New("このフォルダは、すでに共有に使われています")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.root.FS()
	copyOne := func(from, to string, mtime time.Time) error {
		r, err := src.Open(from)
		if err != nil {
			return err
		}
		defer r.Close()
		return copyInto(root, to, r, mtime)
	}
	// 記録は最後に置く。途中で失敗した場所が、共有フォルダとして開かれないようにするため。
	for _, e := range s.m {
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
	if items, err := fs.ReadDir(src, TrashDir); err == nil {
		for _, it := range items {
			if err := copyOne(TrashDir+"/"+it.Name(), TrashDir+"/"+it.Name(), time.Now()); err != nil {
				return err
			}
		}
	}
	return copyOne(IndexFile, IndexFile, time.Now())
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
