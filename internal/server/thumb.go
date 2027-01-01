package server

import (
	"context"
	"errors"
	_ "image/gif"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"localdesk/internal/ids"
	"localdesk/internal/media"
	"localdesk/internal/platform"
)

var (
	thumbSlots = make(chan struct{}, 3)
	noThumb    sync.Map // 作れなかったものと、次に試してよい時刻。表示のたびには試し直さない
)

func thumbable(ext string) bool {
	t, ok := media.Type(ext)
	return ok && (strings.HasPrefix(t, "image/") || strings.HasPrefix(t, "video/") || t == "application/pdf")
}

// localThumb は、この PC にある中身から縮小版を作り、そのファイルの場所を返す。
func (n *Node) localThumb(hash, ext string, large bool) (string, error) {
	ext = strings.ToLower(ext)
	if !ids.ValidHash(hash) || !thumbable(ext) {
		return "", media.ErrNoThumb
	}
	size, suffix := 480, ""
	if large {
		size, suffix = 2000, "-l"
	}
	dir := filepath.Join(n.opt.Home, "thumbs")
	out := filepath.Join(dir, hash+suffix+".jpg")
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	if until, bad := noThumb.Load(hash + suffix); bad && time.Now().Before(until.(time.Time)) {
		return "", media.ErrNoThumb
	}
	st := n.getStore()
	if st == nil {
		return "", media.ErrNoThumb
	}
	f, err := st.Open(hash)
	if err != nil {
		return "", err
	}
	defer f.Close()
	thumbSlots <- struct{}{}
	defer func() { <-thumbSlots }()
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	tmp := filepath.Join(dir, ids.New(8)+".tmp.jpg")
	defer os.Remove(tmp)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err = media.Thumb(f, tmp, size)
	if err != nil {
		err = platform.OSThumb(ctx, f, ext, tmp, size)
	}
	if err != nil {
		// PC が混んでいて間に合わなかっただけなら、すぐに試し直す。
		wait := time.Hour
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			wait = time.Minute
		}
		noThumb.Store(hash+suffix, time.Now().Add(wait))
		return "", media.ErrNoThumb
	}
	return out, os.Rename(tmp, out)
}

func (n *Node) serveThumb(w http.ResponseWriter, r *http.Request) {
	hash, ext, s := r.FormValue("hash"), r.FormValue("ext"), r.FormValue("s")
	if !ids.ValidHash(hash) || !thumbable(ext) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	if p, err := n.localThumb(hash, ext, s == "l"); err == nil {
		if f, err := os.Open(p); err == nil {
			defer f.Close()
			http.ServeContent(w, r, "", time.Time{}, f)
			return
		}
	}
	// Windows では HEIC と動画の縮小版を作れないので、Mac が起動していれば頼む。
	for _, p := range n.holders(hash) {
		res, err := n.peerDo(r.Context(), p, "GET", "/peer/thumb?hash="+hash+"&ext="+ext+"&s="+s, nil, nil)
		if err != nil {
			continue
		}
		if res.StatusCode == 200 {
			io.Copy(w, res.Body)
			res.Body.Close()
			return
		}
		res.Body.Close()
	}
	w.Header().Del("Cache-Control")
	http.NotFound(w, r)
}
