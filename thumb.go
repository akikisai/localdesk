package main

import (
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	errNoThumb = errors.New("縮小版を作れません")
	thumbSlots = make(chan struct{}, 3)
	noThumb    sync.Map // 作れなかったものと、次に試してよい時刻。表示のたびには試し直さない
)

func thumbable(ext string) bool {
	t, ok := shown(ext)
	return ok && (strings.HasPrefix(t, "image/") || strings.HasPrefix(t, "video/") || t == "application/pdf")
}

// localThumb は、この PC にある中身から縮小版を作り、そのファイルの場所を返す。
func (n *Node) localThumb(hash, ext string, large bool) (string, error) {
	ext = strings.ToLower(ext)
	if !validHash(hash) || !thumbable(ext) {
		return "", errNoThumb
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
		return "", errNoThumb
	}
	st := n.getStore()
	if st == nil {
		return "", errNoThumb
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
	tmp := filepath.Join(dir, randID(8)+".tmp.jpg")
	defer os.Remove(tmp)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err = goThumb(f, tmp, size)
	if err != nil {
		err = osThumb(ctx, f, ext, tmp, size)
	}
	if err != nil {
		// PC が混んでいて間に合わなかっただけなら、すぐに試し直す。
		wait := time.Hour
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			wait = time.Minute
		}
		noThumb.Store(hash+suffix, time.Now().Add(wait))
		return "", errNoThumb
	}
	return out, os.Rename(tmp, out)
}

func (n *Node) serveThumb(w http.ResponseWriter, r *http.Request) {
	hash, ext, s := r.FormValue("hash"), r.FormValue("ext"), r.FormValue("s")
	if !validHash(hash) || !thumbable(ext) {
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

func goThumb(f *os.File, out string, size int) error {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	cfg, _, err := image.DecodeConfig(f)
	// 小さいファイルでも、広げると巨大になる画像でメモリを使い切らないようにする。
	if err != nil || cfg.Width*cfg.Height > 120_000_000 || cfg.Width < 1 || cfg.Height < 1 {
		return errNoThumb
	}
	f.Seek(0, io.SeekStart)
	orient := exifOrientation(f)
	f.Seek(0, io.SeekStart)
	img, _, err := image.Decode(f)
	if err != nil {
		return err
	}
	o, err := os.Create(out)
	if err != nil {
		return err
	}
	defer o.Close()
	return jpeg.Encode(o, rotate(shrink(img, size), orient), &jpeg.Options{Quality: 82})
}

func shrink(src image.Image, size int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	nw, nh := w, h
	if m := max(w, h); m > size {
		nw, nh = max(1, w*size/m), max(1, h*size/m)
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := range nh {
		y0, y1 := y*h/nh, max((y+1)*h/nh, y*h/nh+1)
		for x := range nw {
			x0, x1 := x*w/nw, max((x+1)*w/nw, x*w/nw+1)
			sy, sx := max(1, (y1-y0)/4), max(1, (x1-x0)/4)
			var r, g, bl, a, c uint32
			for yy := y0; yy < y1; yy += sy {
				for xx := x0; xx < x1; xx += sx {
					pr, pg, pb, pa := src.At(b.Min.X+xx, b.Min.Y+yy).RGBA()
					r, g, bl, a, c = r+pr>>8, g+pg>>8, bl+pb>>8, a+pa>>8, c+1
				}
			}
			// JPEG は透明を持てないので、白い地に重ねる。
			w := 255 - a/c
			dst.SetRGBA(x, y, color.RGBA{uint8(r/c + w), uint8(g/c + w), uint8(bl/c + w), 255})
		}
	}
	return dst
}

func rotate(s *image.RGBA, o int) image.Image {
	if o < 2 || o > 8 {
		return s
	}
	w, h := s.Rect.Dx(), s.Rect.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	d := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			d.SetRGBA(dx, dy, s.RGBAAt(x, y))
		}
	}
	return d
}

// exifOrientation は、スマホの写真に書かれた「本来の向き」を読む。
func exifOrientation(r io.Reader) int {
	b := make([]byte, 128<<10)
	m, _ := io.ReadFull(r, b)
	b = b[:m]
	if len(b) < 4 || b[0] != 0xff || b[1] != 0xd8 {
		return 1
	}
	for i := 2; i+4 <= len(b) && b[i] == 0xff; {
		l := int(binary.BigEndian.Uint16(b[i+2:]))
		end := min(i+2+l, len(b))
		if b[i+1] == 0xda || l < 2 {
			break
		}
		if b[i+1] == 0xe1 && end-i > 18 && string(b[i+4:i+10]) == "Exif\x00\x00" {
			t := b[i+10 : end]
			var bo binary.ByteOrder = binary.BigEndian
			if t[0] == 'I' {
				bo = binary.LittleEndian
			}
			off := int(bo.Uint32(t[4:]))
			if off < 8 || off+2 > len(t) {
				return 1
			}
			for k := range int(bo.Uint16(t[off:])) {
				p := off + 2 + k*12
				if p+12 > len(t) {
					return 1
				}
				if bo.Uint16(t[p:]) == 0x0112 {
					return int(bo.Uint16(t[p+8:]))
				}
			}
		}
		i = end
	}
	return 1
}
