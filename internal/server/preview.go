package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"localdesk/internal/ids"
	"localdesk/internal/media"
	"localdesk/internal/platform"
	"localdesk/internal/store"
)

// 書類のプレビューは、PC に付属の機能でページの画像か、動きの無い HTML に変えて見せる。
// iPhone の版や入っているアプリに左右されず、書類の中のプログラムも動かない。

const (
	pageChunk   = 4
	previewKeep = 14 * 24 * time.Hour
	previewMax  = 300 << 20
)

// Pages は、書類の形を表す。Pages はページごとの幅と高さで、HTML のときは空になる。
type Pages struct {
	Pages [][2]float64 `json:"pages,omitempty"`
	HTML  bool         `json:"html,omitempty"`
	Width int          `json:"width,omitempty"`
}

var (
	pageWidths   = map[string]int{"1400": 1400, "2600": 2600}
	previewSlots = make(chan struct{}, 2)
	previewLocks sync.Map
	noPreview    sync.Map
)

func officeExt(ext string) bool {
	switch ext {
	case ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".rtf", ".pages", ".numbers", ".key":
		return true
	}
	return false
}

// preview は、この PC で作ったプレビューの 1 つ（meta、page、html）のファイルの場所を返す。
func (n *Node) preview(hash, ext, what string, page, width int) (string, error) {
	ext = strings.ToLower(ext)
	if !ids.ValidHash(hash) || (ext != ".pdf" && !officeExt(ext)) || page < 0 {
		return "", media.ErrNoThumb
	}
	dir := filepath.Join(n.opt.Home, "previews", hash)
	want := filepath.Join(dir, map[string]string{"meta": "meta.json", "html": "doc.html", "page": fmt.Sprintf("p%d-%d.jpg", page, width)}[what])
	if _, err := os.Stat(want); err == nil {
		return want, nil
	}
	if _, bad := noPreview.Load(hash); bad {
		return "", media.ErrNoThumb
	}
	l, _ := previewLocks.LoadOrStore(hash, &sync.Mutex{})
	l.(*sync.Mutex).Lock()
	defer l.(*sync.Mutex).Unlock()
	if _, err := os.Stat(want); err == nil {
		return want, nil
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
	if fi, err := f.Stat(); err != nil || fi.Size() > previewMax {
		return "", media.ErrNoThumb
	}
	// 一覧の縮小版を待たずに開けるよう、枠を分ける。
	previewSlots <- struct{}{}
	defer func() { <-previewSlots }()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(dir, "tmp")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	pdf := filepath.Join(dir, "doc.pdf")
	if ext == ".pdf" {
		pdf = filepath.Join(tmp, "in.pdf")
	}
	if _, err := os.Stat(pdf); err != nil {
		in := filepath.Join(tmp, "in"+ext)
		if err := copyTo(f, in); err != nil {
			return "", err
		}
		if ext != ".pdf" && what == "meta" {
			if err := platform.OSDoc(ctx, in, tmp); err != nil {
				noPreview.Store(hash, true)
				return "", media.ErrNoThumb
			}
			if width, err := packHTML(tmp, filepath.Join(dir, "doc.html")); err == nil {
				return want, writeMeta(want, Pages{HTML: true, Width: width})
			}
			if err := os.Rename(filepath.Join(tmp, "Preview.pdf"), pdf); err != nil {
				noPreview.Store(hash, true)
				return "", media.ErrNoThumb
			}
		}
	}
	if what == "html" {
		return "", media.ErrNoThumb
	}
	from := page - page%pageChunk
	if width == 0 {
		from, width = 0, 1400
	}
	sizes, err := platform.OSPages(ctx, pdf, tmp, from, pageChunk, width)
	if err != nil || len(sizes) == 0 {
		if what == "meta" {
			noPreview.Store(hash, true)
		}
		return "", media.ErrNoThumb
	}
	for i := from; i < from+pageChunk && i < len(sizes); i++ {
		name := fmt.Sprintf("p%d-%d.jpg", i, width)
		if err := os.Rename(filepath.Join(tmp, name), filepath.Join(dir, name)); err != nil {
			return "", err
		}
	}
	if what == "meta" {
		return want, writeMeta(want, Pages{Pages: sizes})
	}
	_, err = os.Stat(want)
	return want, err
}

func writeMeta(p string, m Pages) error {
	b, _ := json.Marshal(m)
	return os.WriteFile(p, b, 0o600)
}

func copyTo(f *os.File, out string) error {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	w, err := os.Create(out)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, f)
	if e := w.Close(); err == nil {
		err = e
	}
	return err
}

// packHTML は、変換した HTML に画像などの付属のファイルを埋め込み、1 つのファイルにする。
func packHTML(dir, out string) (int, error) {
	b, err := os.ReadFile(filepath.Join(dir, "Preview.html"))
	if err != nil {
		return 0, err
	}
	items, _ := filepath.Glob(filepath.Join(dir, "Attachment*"))
	// 長い名前から置き換え、Attachment1 が Attachment12 に当たらないようにする。
	sort.Slice(items, func(i, j int) bool { return len(items[i]) > len(items[j]) })
	var pairs []string
	for pass := 0; pass < 2; pass++ {
		// 1 回目は画像と書式、2 回目はそれを使うシートの HTML を埋め込む。
		for _, p := range items {
			ext := strings.ToLower(filepath.Ext(p))
			if (ext == ".html") != (pass == 1) {
				continue
			}
			c, err := os.ReadFile(p)
			if err != nil {
				return 0, err
			}
			t, ok := media.Type(ext)
			if !ok {
				t = map[string]string{".css": "text/css", ".html": "text/html", ".tiff": "image/tiff", ".svg": "image/svg+xml"}[ext]
			}
			if t == "" {
				continue
			}
			if ext == ".html" || ext == ".css" {
				c = []byte(strings.NewReplacer(pairs...).Replace(string(c)))
				t += ";charset=utf-8"
			}
			pairs = append(pairs, filepath.Base(p), "data:"+t+";base64,"+base64.StdEncoding.EncodeToString(c))
		}
	}
	width := 0
	if p, err := os.ReadFile(filepath.Join(dir, "PreviewProperties.plist")); err == nil {
		width = plistInt(string(p), "Width")
	}
	return width, os.WriteFile(out, []byte(strings.NewReplacer(pairs...).Replace(string(b))), 0o600)
}

func plistInt(s, key string) int {
	_, s, ok := strings.Cut(s, "<key>"+key+"</key>")
	if !ok {
		return 0
	}
	_, s, _ = strings.Cut(s, ">")
	s, _, _ = strings.Cut(s, "<")
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return int(v)
}

func previewArgs(r *http.Request) (hash, ext, what string, page, width int, ok bool) {
	q := r.URL.Query()
	what = q.Get("what")
	page, _ = strconv.Atoi(q.Get("i"))
	width = pageWidths[q.Get("w")]
	return q.Get("hash"), q.Get("ext"), what, page, width, what == "meta" || what == "html" || (what == "page" && width > 0)
}

var previewTypes = map[string]string{"meta": "application/json", "html": "text/html; charset=utf-8", "page": "image/jpeg"}

func (n *Node) servePreview(w http.ResponseWriter, r *http.Request) {
	hash, ext, what, page, width, ok := previewArgs(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	head := func() {
		w.Header().Set("Content-Type", previewTypes[what])
		w.Header().Set("Cache-Control", "private, max-age=86400")
		if what == "html" {
			// 書類の中身なので、プログラムと外部への通信をすべて止める。
			w.Header().Set("Content-Security-Policy", "sandbox allow-same-origin; default-src 'none'; img-src data:; style-src 'unsafe-inline' data:; font-src data:; frame-src data:; frame-ancestors 'self'")
		}
	}
	if p, err := n.preview(hash, ext, what, page, width); err == nil {
		if f, err := os.Open(p); err == nil {
			defer f.Close()
			head()
			http.ServeContent(w, r, "", time.Time{}, f)
			return
		}
	}
	// この PC で作れない種類は、同じファイルを持つほかの PC に頼む。
	q := url.Values{"hash": {hash}, "ext": {ext}, "what": {what}, "i": {strconv.Itoa(page)}, "w": {strconv.Itoa(width)}}
	if ids.ValidHash(hash) {
		for _, p := range n.holders(hash) {
			res, err := n.peerDo(r.Context(), p, "GET", "/peer/preview?"+q.Encode(), nil, nil)
			if err != nil {
				continue
			}
			if res.StatusCode == 200 {
				head()
				io.Copy(w, res.Body)
				res.Body.Close()
				return
			}
			res.Body.Close()
		}
	}
	fail(w, http.StatusNotFound, "プレビューを表示できません")
}

func (n *Node) peerPreview(w http.ResponseWriter, r *http.Request) {
	hash, ext, what, page, width, ok := previewArgs(r)
	if ok {
		if p, err := n.preview(hash, ext, what, page, width); err == nil {
			w.Header().Set("Content-Type", previewTypes[what])
			http.ServeFile(w, r, p)
			return
		}
	}
	http.NotFound(w, r)
}

// sweepCache は、完全に削除したファイルの縮小版とプレビューを消す。
// プレビューは大きいので、しばらく使っていないものも消す。必要になれば作り直せる。
func (n *Node) sweepCache(st *store.Store) {
	live := map[string]bool{}
	for _, e := range st.Snapshot() {
		if !e.Dir && !e.Purged {
			live[e.Hash] = true
		}
	}
	for _, kind := range []string{"thumbs", "previews"} {
		dir := filepath.Join(n.opt.Home, kind)
		items, _ := os.ReadDir(dir)
		for _, it := range items {
			hash, _, _ := strings.Cut(strings.TrimSuffix(it.Name(), ".jpg"), "-")
			fi, err := it.Info()
			if err != nil || !ids.ValidHash(hash) {
				continue
			}
			if !live[hash] || (kind == "previews" && time.Since(fi.ModTime()) > previewKeep) {
				os.RemoveAll(filepath.Join(dir, it.Name()))
			}
		}
	}
}
