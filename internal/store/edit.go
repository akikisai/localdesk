package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"localdesk/internal/ids"
	"localdesk/internal/names"
)

func (s *Store) writeTmp(r io.Reader) (name, hash string, size int64, err error) {
	if !s.Alive() {
		return "", "", 0, ErrGone
	}
	name = tmpDir + "/" + ids.New(12)
	f, err := s.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", "", 0, err
	}
	h := sha256.New()
	size, err = io.Copy(io.MultiWriter(f, h), r)
	if err == nil {
		err = f.Sync()
	}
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
	p, _, err := s.AddOver(dir, name, "", mtime, size, by, r)
	return p, err
}

// AddOver は、over と中身が一致する同じ名前のファイルがあれば、ゴミ箱へ移して置き換える。
// 確認の画面を出している間に変わっていたら置き換えず、番号を付けて両方残す。
// 2 つ目の戻り値は、同じ中身がすでにあって何もしなかったことを表す。
func (s *Store) AddOver(dir, name, over string, mtime, size int64, by Origin, r io.Reader) (string, bool, error) {
	if names.Ignored(name) {
		return "", false, errHidden
	}
	name = names.Clean(name)
	p := path.Join(dir, name)
	if !names.ValidPath(p) {
		return "", false, errBadPath
	}
	tmp, hash, n, err := s.writeTmp(r)
	if err != nil {
		return "", false, err
	}
	defer s.root.Remove(tmp)
	if size >= 0 && n != size {
		return "", false, errors.New("接続が切れました")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkParent(p); err != nil {
		return "", false, err
	}
	first := p
	for i := 2; ; i++ {
		e := s.m[Key(p)]
		_, derr := s.root.Lstat(p)
		if e != nil && !e.Deleted && !e.Dir && e.Hash == hash && e.Have() {
			return e.Path, true, nil
		}
		if i == 2 && over != "" && e != nil && !e.Deleted && !e.Dir && e.Hash == over {
			if err := s.retire(e, by); err == nil {
				p = e.Path
				break
			} else if !errors.Is(err, ErrStale) {
				return "", false, err
			}
		}
		if (e == nil || e.Deleted) && errors.Is(derr, fs.ErrNotExist) {
			break
		}
		p = names.Numbered(first, i)
	}
	if err := s.commitTmp(tmp, p, mtime); err != nil {
		return "", false, err
	}
	it, err := s.stat(p)
	if err != nil {
		return "", false, err
	}
	s.spare(p, hash)
	old := s.m[Key(p)]
	s.put(&Entry{Path: p, Size: it.size, Mtime: it.mtime, Hash: hash, Hist: histOf(old), Vers: versOf(old), Origin: by, AddedAt: NowMs(),
		Ver: nextVer(old), By: by, Local: &Local{Hash: hash, Size: it.size, Mtime: it.mtime}})
	return p, false, nil
}

// Found は、入れようとした名前ですでにある項目を表す。
type Found struct {
	Path   string `json:"path"`
	Dir    bool   `json:"dir"`
	Size   int64  `json:"size"`
	Mtime  int64  `json:"mtime"`
	Hash   string `json:"hash"`
	Origin Origin `json:"origin"`
	Free   string `json:"free"`
}

// Clash は、dir に name を入れるとぶつかる項目を返す。ぶつからなければ nil を返す。
func (s *Store) Clash(dir, name string) *Found {
	name = names.Clean(name)
	e, ok := s.Get(path.Join(dir, name))
	if !ok || e.Deleted {
		return nil
	}
	return &Found{e.Path, e.Dir, e.Size, e.Mtime, e.Hash, e.Origin, s.FreeName(dir, name, "")}
}

// Ensure は、フォルダが無ければ作る。すでにあればそのまま使う。
func (s *Store) Ensure(p string, by Origin) error {
	if e, ok := s.Get(p); ok && !e.Deleted && e.Dir {
		return nil
	}
	return s.Mkdir(p, by)
}

func (s *Store) Mkdir(p string, by Origin) error {
	p = names.Compose(p)
	if !names.ValidPath(p) || names.Clean(path.Base(p)) != path.Base(p) {
		return errBadPath
	}
	if !s.Alive() {
		return ErrGone
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.m[Key(p)]
	if old != nil && !old.Deleted {
		return ErrExists
	}
	if fi, err := s.root.Lstat(p); err == nil && !fi.IsDir() {
		return ErrExists
	}
	if err := s.checkParent(p); err != nil {
		return err
	}
	if err := s.root.MkdirAll(p, 0o755); err != nil {
		return err
	}
	s.spare(p, "")
	s.put(&Entry{Path: p, Dir: true, Hist: histOf(old), Vers: versOf(old), Origin: by, AddedAt: NowMs(), Ver: nextVer(old), By: by, Local: &Local{}})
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
	e := s.m[Key(p)]
	if e == nil || e.Deleted || e.Dir {
		return "", ErrNotFound
	}
	if e.Hash == hash {
		return hash, nil
	}
	if e.Hash != base {
		return "", ErrStale
	}
	// 別のアプリが保存した直後で、まだ取り込んでいない変更も上書きしない。
	var was *Local
	if it, err := s.stat(e.Path); err == nil && !it.is(e.Local) {
		return "", ErrStale
	} else if err == nil {
		was = e.Local
	}
	if err := s.replace(tmp, e.Path, NowMs(), was); err != nil {
		return "", err
	}
	it, err := s.stat(e.Path)
	if err != nil {
		return "", err
	}
	n := *e
	n.Hash, n.Size, n.Mtime, n.Hist = hash, it.size, it.mtime, histOf(e)
	n.Ver, n.Vers, n.By = nextVer(e), versOf(e), by
	n.Local = &Local{Hash: hash, Size: it.size, Mtime: it.mtime}
	s.put(&n)
	return hash, nil
}

// Move は、名前の変更と移動を行う。フォルダは中身ごと動かす。
// ほかの PC には「古い名前を消した」と「新しい名前を足した」として伝わり、中身は手元から移すので送り直さない。
func (s *Store) Move(from, to string, by Origin) error {
	_, err := s.MoveOver(from, to, "", by)
	return err
}

// MoveOver は、移動先に同じ名前があるときの扱いを on で選ぶ。
// both は番号を付けて両方残し、replace は元のファイルをゴミ箱へ移して置き換える。空なら断る。
func (s *Store) MoveOver(from, to, on string, by Origin) (string, error) {
	to = names.Compose(to)
	if !names.ValidPath(to) || names.Clean(path.Base(to)) != path.Base(to) {
		return "", errBadPath
	}
	if !s.Alive() {
		return "", ErrGone
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	kf, kt := Key(from), Key(to)
	top := s.m[kf]
	if top == nil || top.Deleted {
		return "", ErrNotFound
	}
	if top.Path == to {
		return to, nil
	}
	if strings.HasPrefix(kt, kf+"/") {
		return "", errors.New("フォルダをその中に移動することはできません")
	}
	if d := path.Dir(to); d != "." {
		if e := s.m[Key(d)]; e == nil || e.Deleted || !e.Dir {
			return "", errors.New("移動先のフォルダが見つかりません")
		}
	}
	var over *Entry
	for i := 2; kf != kt; i++ {
		e := s.m[kt]
		if _, err := s.root.Lstat(to); (e == nil || e.Deleted) && errors.Is(err, fs.ErrNotExist) {
			break
		}
		if on == "replace" && i == 2 && e != nil && !e.Deleted && !e.Dir && !top.Dir {
			over, to = e, e.Path
			break
		}
		if on != "both" {
			return "", ErrExists
		}
		if i == 2 {
			from = to
		}
		if to = names.Numbered(from, i); top.Dir {
			to = from + fmt.Sprintf(" %d", i)
		}
		kt = Key(to)
	}
	var list []*Entry
	for k, e := range s.m {
		if e.Deleted || (k != kf && !strings.HasPrefix(k, kf+"/")) {
			continue
		}
		// 手元に最新の中身が無いまま動かすと、唯一の中身を失うことがある。
		if !e.Have() && !(e.Dir && e.Local != nil) {
			return "", errors.New("同期が終わっていない項目があります。完了してからもう一度お試しください")
		}
		if it, err := s.stat(e.Path); err != nil || !it.is(e.Local) {
			return "", errors.New("変更を反映しています。少し待ってからもう一度お試しください")
		}
		list = append(list, e)
	}
	if over != nil {
		if err := s.retire(over, by); err != nil {
			return "", err
		}
	}
	if err := s.root.Rename(top.Path, to); err != nil {
		return "", fmt.Errorf("「%s」を変更できません。ほかのアプリで開いていないか確認してください", path.Base(top.Path))
	}
	for _, e := range list {
		p := to + e.Path[len(top.Path):]
		n := *e
		n.Path, n.By = p, by
		if kf == kt {
			n.Ver, n.Vers = nextVer(e), versOf(e)
			s.put(&n)
			continue
		}
		s.spare(p, e.Hash)
		at := s.m[Key(p)]
		n.Ver, n.Hist, n.Vers, n.Seq = nextVer(at), histOf(at), versOf(at), 0
		s.put(&n)
		// 中身は新しい名前で残っているので、ゴミ箱には出さない。
		old := *e
		s.tombstone(&old, e, by)
		old.Purged, old.Trash = true, false
		s.put(&old)
	}
	return to, nil
}

// Delete は、ファイルをゴミ箱へ移し、削除したことを記録する。フォルダは中身ごと消す。
func (s *Store) Delete(paths []string, by Origin) error {
	if !s.Alive() {
		return ErrGone
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	targets := map[string]*Entry{}
	for _, p := range paths {
		k := Key(p)
		for kk, e := range s.m {
			if !e.Deleted && (kk == k || strings.HasPrefix(kk, k+"/")) {
				targets[kk] = e
			}
		}
	}
	if len(targets) == 0 {
		return ErrNotFound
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
				if err := s.trashFile(e.Path, h, &Local{Hash: h, Size: it.size, Mtime: it.mtime}); err != nil {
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
