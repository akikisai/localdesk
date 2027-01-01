package server

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"localdesk/internal/ids"
	"localdesk/internal/names"
	"localdesk/internal/platform"
	"localdesk/internal/store"
)

func (n *Node) openWorkspace(dir string) error {
	me := n.selfLocked()
	n.me.Store(&me)
	st, err := store.Open(dir, func() store.Origin { return *n.me.Load() }, n.changed)
	if err != nil {
		return err
	}
	n.store = st
	n.problem = ""
	n.retry = map[string]*retry{}
	// 開いた記録が前と同じとは限らないので、ほかの PC とは、どちらの向きも最初から受け取り直す。
	n.epoch = ids.New(8)
	n.peers = map[string]*peerState{}
	return nil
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
			if _, err := os.Stat(filepath.Join(dir, store.MetaDir)); err == nil {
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

func (n *Node) setProblem(st *store.Store, err error) {
	n.mu.Lock()
	p := ""
	if errors.Is(err, store.ErrGone) {
		p = "missing"
		if n.store == st {
			st.Release()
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
		defer old.Pause()()
		if err := old.CopyTo(dir); err != nil {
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
		time.AfterFunc(time.Minute, func() { old.Release() })
	}
	n.cfg.Workspace = dir
	return n.save()
}

// defaultWorkspace は、最初に勧める保存先を返す。
// 書類フォルダがクラウドと同期していると、大きなファイルまで上がってしまうので、
// そのときだけホームの直下にする。
func defaultWorkspace() string {
	home, _ := os.UserHomeDir()
	docs, synced := platform.DocumentsDir(home)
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
		if p != dir && names.Ignored(d.Name()) {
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
