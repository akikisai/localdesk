package store

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"localdesk/internal/names"
)

var copySuffix = regexp.MustCompile(` のコピー( \d+)?$`)

var errNotHere = errors.New("この PC にはまだ同期されていません。「ダウンロード」をお使いください")

// FullPaths は、ほかのアプリに渡すために、この PC にある実際のファイルの場所を返す。
// 中身がそろっていないフォルダは、欠けたまま渡さないよう断る。
func (s *Store) FullPaths(paths []string) ([]string, error) {
	var out []string
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range paths {
		e := s.m[Key(p)]
		if e == nil || e.Deleted {
			return nil, ErrNotFound
		}
		if e.Local == nil || (!e.Dir && !e.Have()) {
			return nil, errNotHere
		}
		if e.Dir {
			for k, c := range s.m {
				if strings.HasPrefix(k, Key(p)+"/") && !c.Deleted && !c.Dir && !c.Have() {
					return nil, errNotHere
				}
			}
		}
		out = append(out, filepath.Join(s.Dir, filepath.FromSlash(e.Path)))
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return out, nil
}

// filesUnder は、paths とその中にあるファイルをすべて返す。
func (s *Store) filesUnder(paths []string) []Entry {
	return slices.DeleteFunc(s.Under(paths), func(e Entry) bool { return e.Dir })
}

// Under は、選んだ項目と、その中にあるフォルダとファイルを返す。
func (s *Store) Under(paths []string) []Entry {
	var list []Entry
	for _, e := range s.Snapshot() {
		for _, p := range paths {
			if !e.Deleted && (Key(e.Path) == Key(p) || strings.HasPrefix(Key(e.Path), Key(p)+"/")) {
				list = append(list, e)
				break
			}
		}
	}
	return list
}

// FreeName は、dir の中で使われていない名前を返す。
func (s *Store) FreeName(dir, stem, ext string) string {
	name := stem + ext
	for i := 2; ; i++ {
		e, ok := s.Get(path.Join(dir, name))
		_, err := s.root.Lstat(path.Join(dir, name))
		if (!ok || e.Deleted) && errors.Is(err, fs.ErrNotExist) {
			return name
		}
		name = fmt.Sprintf("%s %d%s", stem, i, ext)
	}
}

// ImportClash は、srcs を dir に貼り付けるとぶつかる項目を、元の名前ごとに返す。
func (s *Store) ImportClash(dir string, srcs []string) map[string]clashPair {
	out := map[string]clashPair{}
	for _, src := range srcs {
		fi, err := os.Lstat(src)
		name := filepath.Base(src)
		if err != nil || names.Ignored(name) || (!fi.IsDir() && !fi.Mode().IsRegular()) || sameDir(filepath.Dir(src), filepath.Join(s.Dir, filepath.FromSlash(dir))) {
			continue
		}
		if f := s.Clash(dir, name); f != nil {
			out[name] = clashPair{f, Found{Path: name, Dir: fi.IsDir(), Size: fi.Size(), Mtime: fi.ModTime().UnixMilli()}}
		}
	}
	return out
}

type clashPair struct {
	Old *Found `json:"old"`
	New Found  `json:"new"`
}

// Import は、この PC にあるファイルやフォルダを dir にコピーし、できた項目の場所を返す。
// on には、ぶつかったときの扱いを元の名前ごとに入れる。無いものは両方残す。
func (s *Store) Import(dir string, srcs []string, by Origin, on map[string]string, suffix string) ([]string, error) {
	if dir != "" {
		if e, ok := s.Get(dir); !ok || e.Deleted || !e.Dir {
			return nil, ErrNotFound
		}
	}
	dst, err := filepath.EvalSymlinks(filepath.Join(s.Dir, filepath.FromSlash(dir)))
	if err != nil {
		return nil, ErrGone
	}
	var out []string
	for _, src := range srcs {
		fi, err := os.Lstat(src)
		if err != nil {
			return out, errors.New("コピーしたファイルが見つかりません")
		}
		if names.Ignored(filepath.Base(src)) {
			continue
		}
		how := on[filepath.Base(src)]
		if how == "skip" {
			continue
		}
		name, ext := names.Clean(filepath.Base(src)), ""
		if !fi.IsDir() {
			ext = path.Ext(name)
		}
		stem := strings.TrimSuffix(name, ext)
		if sameDir(filepath.Dir(src), dst) {
			stem = copySuffix.ReplaceAllString(stem, "") + suffix
		}
		switch {
		case fi.Mode().IsRegular():
			to, over := s.FreeName(dir, stem, ext), ""
			if f := s.Clash(dir, name); how == "replace" && f != nil && !f.Dir {
				to, over = name, f.Hash
			}
			p, err := s.importFile(dir, to, over, src, by)
			if err != nil {
				return out, err
			}
			out = append(out, p)
		case fi.IsDir():
			if Within(dst, src) {
				return out, errors.New("フォルダを、そのフォルダ自身の中にはコピーできません")
			}
			top := path.Join(dir, s.FreeName(dir, stem, ""))
			if f := s.Clash(dir, name); how == "merge" && f != nil && f.Dir {
				top = f.Path
			}
			if err := s.importDir(top, src, by); err != nil {
				return out, err
			}
			out = append(out, top)
		}
	}
	if len(out) == 0 && !slices.Contains(slices.Collect(maps.Values(on)), "skip") {
		return nil, errors.New("コピーできるファイルがありません")
	}
	return out, nil
}

// 同じ場所でも、濁点の持ち方や大文字と小文字で文字が違うことがあるので、実体で比べる。
func sameDir(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}

func Within(p, dir string) bool {
	for ; ; p = filepath.Dir(p) {
		if sameDir(p, dir) {
			return true
		}
		if p == filepath.Dir(p) {
			return false
		}
	}
}

func (s *Store) importFile(dir, name, over, src string, by Origin) (string, error) {
	f, err := os.Open(src)
	if err != nil {
		return "", fmt.Errorf("「%s」を読み込めません", filepath.Base(src))
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	p, _, err := s.AddOver(dir, name, over, fi.ModTime().UnixMilli(), fi.Size(), by, f)
	return p, err
}

func (s *Store) importDir(top, src string, by Origin) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("「%s」を読み込めません", filepath.Base(p))
		}
		if p == src {
			return s.Ensure(top, by)
		}
		if names.Ignored(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		seg := strings.Split(filepath.ToSlash(rel), "/")
		for i := range seg {
			seg[i] = names.Clean(seg[i])
		}
		to := path.Join(top, path.Join(seg...))
		switch {
		case d.IsDir():
			return s.Ensure(to, by)
		case d.Type().IsRegular():
			_, err := s.importFile(path.Dir(to), path.Base(to), "", p, by)
			return err
		}
		return nil
	})
}
