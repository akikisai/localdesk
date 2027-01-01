package main

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var copySuffix = regexp.MustCompile(` のコピー( \d+)?$`)

var errNotHere = errors.New("この PC にはまだ同期されていません。「ダウンロード」をお使いください")

// fullPaths は、ほかのアプリに渡すために、この PC にある実際のファイルの場所を返す。
// 中身がそろっていないフォルダは、欠けたまま渡さないよう断る。
func (s *Store) fullPaths(paths []string) ([]string, error) {
	var out []string
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range paths {
		e := s.m[key(p)]
		if e == nil || e.Deleted {
			return nil, errNotFound
		}
		if e.Local == nil || (!e.Dir && !e.have()) {
			return nil, errNotHere
		}
		if e.Dir {
			for k, c := range s.m {
				if strings.HasPrefix(k, key(p)+"/") && !c.Deleted && !c.Dir && !c.have() {
					return nil, errNotHere
				}
			}
		}
		out = append(out, filepath.Join(s.dir, filepath.FromSlash(e.Path)))
	}
	if len(out) == 0 {
		return nil, errNotFound
	}
	return out, nil
}

// filesUnder は、paths とその中にあるファイルをすべて返す。
func (s *Store) filesUnder(paths []string) []Entry {
	return slices.DeleteFunc(s.under(paths), func(e Entry) bool { return e.Dir })
}

// under は、選んだ項目と、その中にあるフォルダとファイルを返す。
func (s *Store) under(paths []string) []Entry {
	var list []Entry
	for _, e := range s.Snapshot() {
		for _, p := range paths {
			if !e.Deleted && (key(e.Path) == key(p) || strings.HasPrefix(key(e.Path), key(p)+"/")) {
				list = append(list, e)
				break
			}
		}
	}
	return list
}

// freeName は、dir の中で使われていない名前を返す。
func (s *Store) freeName(dir, stem, ext string) string {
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

// importClash は、srcs を dir に貼り付けるとぶつかる項目を、元の名前ごとに返す。
func (s *Store) importClash(dir string, srcs []string) map[string]clashPair {
	out := map[string]clashPair{}
	for _, src := range srcs {
		fi, err := os.Lstat(src)
		name := filepath.Base(src)
		if err != nil || ignored(name) || (!fi.IsDir() && !fi.Mode().IsRegular()) || sameDir(filepath.Dir(src), filepath.Join(s.dir, filepath.FromSlash(dir))) {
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
			return nil, errNotFound
		}
	}
	dst, err := filepath.EvalSymlinks(filepath.Join(s.dir, filepath.FromSlash(dir)))
	if err != nil {
		return nil, errGone
	}
	var out []string
	for _, src := range srcs {
		fi, err := os.Lstat(src)
		if err != nil {
			return out, errors.New("コピーしたファイルが見つかりません")
		}
		if ignored(filepath.Base(src)) {
			continue
		}
		how := on[filepath.Base(src)]
		if how == "skip" {
			continue
		}
		name, ext := cleanName(filepath.Base(src)), ""
		if !fi.IsDir() {
			ext = path.Ext(name)
		}
		stem := strings.TrimSuffix(name, ext)
		if sameDir(filepath.Dir(src), dst) {
			stem = copySuffix.ReplaceAllString(stem, "") + suffix
		}
		switch {
		case fi.Mode().IsRegular():
			to, over := s.freeName(dir, stem, ext), ""
			if f := s.Clash(dir, name); how == "replace" && f != nil && !f.Dir {
				to, over = name, f.Hash
			}
			p, err := s.importFile(dir, to, over, src, by)
			if err != nil {
				return out, err
			}
			out = append(out, p)
		case fi.IsDir():
			if within(dst, src) {
				return out, errors.New("フォルダを、そのフォルダ自身の中にはコピーできません")
			}
			top := path.Join(dir, s.freeName(dir, stem, ""))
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

func within(p, dir string) bool {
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
		if ignored(d.Name()) {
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
			seg[i] = cleanName(seg[i])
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

// clipRoutes は、この PC のほかのアプリとファイルをやり取りする。PC の画面だけが使える。
func (n *Node) clipRoutes(mux *http.ServeMux) {
	paths := func(w http.ResponseWriter, r *http.Request) []string {
		var in struct{ Paths []string }
		st := n.needStore(w)
		if st == nil || !decode(w, r, &in) {
			return nil
		}
		list, err := st.fullPaths(in.Paths)
		if err != nil {
			reply(w, err)
			return nil
		}
		return list
	}
	mux.HandleFunc("POST /api/paths", func(w http.ResponseWriter, r *http.Request) {
		if list := paths(w, r); list != nil {
			writeJSON(w, list)
		}
	})
	mux.HandleFunc("POST /api/copy", func(w http.ResponseWriter, r *http.Request) {
		if list := paths(w, r); list != nil {
			reply(w, setClipFiles(list))
		}
	})
	mux.HandleFunc("POST /api/paste", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Dir string
			On  map[string]string
		}
		st := n.needStore(w)
		if st == nil || !decode(w, r, &in) {
			return
		}
		tmp, err := os.MkdirTemp("", "localdesk")
		if err != nil {
			reply(w, err)
			return
		}
		defer os.RemoveAll(tmp)
		list, err := clipFiles(filepath.Join(tmp, word(r, "shot")))
		if err == nil && len(list) == 0 {
			// 文章だけをコピーしていたら、メモとして入れる。スマホへ文やリンクを渡すときに使える。
			if text := clipText(); strings.TrimSpace(text) != "" && len(text) < 1_000_000 {
				p, err := st.Add(in.Dir, st.freeName(in.Dir, word(r, "memo"), ".md"), nowMs(), int64(len(text)), sess(r).who, strings.NewReader(text))
				if err != nil {
					reply(w, err)
					return
				}
				writeJSON(w, map[string][]string{"paths": {p}})
				return
			}
			err = errors.New("貼り付けられるファイルがありません")
		}
		if err != nil {
			reply(w, err)
			return
		}
		// 画面の写しは毎回同じ名前なので、聞かずに番号を付ける。
		if in.On == nil && !within(list[0], tmp) {
			if hit := st.importClash(in.Dir, list); len(hit) > 0 {
				writeJSON(w, map[string]any{"clash": hit})
				return
			}
		}
		out, err := st.Import(in.Dir, list, sess(r).who, in.On, word(r, "copy"))
		if err != nil {
			reply(w, err)
			return
		}
		writeJSON(w, map[string][]string{"paths": out})
	})
}
