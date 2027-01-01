package platform

import (
	"bytes"
	"image/png"
	"os"
	"testing"
)

func TestIconPNG(t *testing.T) {
	src, err := os.ReadFile("../../web/icon.png")
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{16, 20, 32, 48, 64} {
		b, err := iconPNG(src, size)
		if err != nil {
			t.Fatal(err)
		}
		m, err := png.Decode(bytes.NewReader(b))
		if err != nil || m.Bounds().Dx() != size || m.Bounds().Dy() != size {
			t.Fatal(size, err)
		}
		if _, _, _, a := m.At(size/2, size/2).RGBA(); a != 0xffff {
			t.Fatal("真ん中が透けている", size)
		}
		if _, _, _, a := m.At(0, 0).RGBA(); a == 0xffff {
			t.Fatal("角が塗られている", size)
		}
	}
}
