package server

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"localdesk/internal/platform"
	"localdesk/internal/store"
)

// clipRoutes は、この PC のほかのアプリとファイルをやり取りする。PC の画面だけが使える。
func (n *Node) clipRoutes(mux *http.ServeMux) {
	paths := func(w http.ResponseWriter, r *http.Request) []string {
		var in struct{ Paths []string }
		st := n.needStore(w)
		if st == nil || !decode(w, r, &in) {
			return nil
		}
		list, err := st.FullPaths(in.Paths)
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
			reply(w, platform.SetClipFiles(list))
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
		list, err := platform.ClipFiles(filepath.Join(tmp, word(r, "shot")))
		if err == nil && len(list) == 0 {
			// 文章だけをコピーしていたら、メモとして入れる。スマホへ文やリンクを渡すときに使える。
			if text := platform.ClipText(); strings.TrimSpace(text) != "" && len(text) < 1_000_000 {
				p, err := st.Add(in.Dir, st.FreeName(in.Dir, word(r, "memo"), ".md"), store.NowMs(), int64(len(text)), sess(r).who, strings.NewReader(text))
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
		if in.On == nil && !store.Within(list[0], tmp) {
			if hit := st.ImportClash(in.Dir, list); len(hit) > 0 {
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
