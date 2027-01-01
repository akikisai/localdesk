package media

import (
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
)

func Thumb(f *os.File, out string, size int) error {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	cfg, _, err := image.DecodeConfig(f)
	// 小さいファイルでも、広げると巨大になる画像でメモリを使い切らないようにする。
	if err != nil || cfg.Width*cfg.Height > 120_000_000 || cfg.Width < 1 || cfg.Height < 1 {
		return ErrNoThumb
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
	return jpeg.Encode(o, rotate(Shrink(img, size, true), orient), &jpeg.Options{Quality: 82})
}

// Shrink は、長い辺を size に縮める。white なら、透けている所を白い地に重ねる。
func Shrink(src image.Image, size int, white bool) *image.RGBA {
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
			a /= c
			w := uint32(0)
			if white { // JPEG は透明を持てない。
				w, a = 255-a, 255
			}
			dst.SetRGBA(x, y, color.RGBA{uint8(r/c + w), uint8(g/c + w), uint8(bl/c + w), uint8(a)})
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
