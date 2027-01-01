// Package qr は、QR コードを SVG で描く。
package qr

import (
	"errors"
	"fmt"
	"strings"
)

// QR コードは、アドレス 1 つを載せられればよいので、誤り訂正 L の型番 1〜5 だけを作る。
// この範囲はデータを分割しないため、外部のライブラリなしで短く書ける。
var qrData = []int{0, 19, 34, 55, 80, 108}
var qrEC = []int{0, 7, 10, 15, 20, 26}

func gfMul(a, b byte) byte {
	var r byte
	for b > 0 {
		if b&1 == 1 {
			r ^= a
		}
		hi := a & 0x80
		a <<= 1
		if hi != 0 {
			a ^= 0x1d
		}
		b >>= 1
	}
	return r
}

func rsCode(data []byte, n int) []byte {
	gen := []byte{1}
	root := byte(1)
	for range n {
		next := make([]byte, len(gen)+1)
		for i, g := range gen {
			next[i] ^= g
			next[i+1] ^= gfMul(g, root)
		}
		gen = next
		root = gfMul(root, 2)
	}
	rem := make([]byte, n)
	for _, d := range data {
		f := d ^ rem[0]
		copy(rem, rem[1:])
		rem[n-1] = 0
		for i := range n {
			rem[i] ^= gfMul(gen[i+1], f)
		}
	}
	return rem
}

func qrMatrix(s string) ([][]bool, error) {
	v := 1
	for ; v <= 5 && len(s)+2 > qrData[v]; v++ {
	}
	if v > 5 {
		return nil, errors.New("アドレスが長すぎます")
	}
	var bits []bool
	add := func(x, n int) {
		for i := n - 1; i >= 0; i-- {
			bits = append(bits, x>>i&1 == 1)
		}
	}
	add(4, 4)
	add(len(s), 8)
	for i := range len(s) {
		add(int(s[i]), 8)
	}
	total := qrData[v] * 8
	add(0, min(4, total-len(bits)))
	for len(bits)%8 != 0 {
		bits = append(bits, false)
	}
	for p := 0xec; len(bits) < total; p ^= 0xec ^ 0x11 {
		add(p, 8)
	}
	data := make([]byte, qrData[v])
	for i, b := range bits {
		if b {
			data[i/8] |= 0x80 >> (i % 8)
		}
	}
	for _, c := range rsCode(data, qrEC[v]) {
		add(int(c), 8)
	}

	size := 17 + 4*v
	m, fixed := make([][]bool, size), make([][]bool, size)
	for i := range m {
		m[i], fixed[i] = make([]bool, size), make([]bool, size)
	}
	set := func(x, y int, b bool) {
		if x >= 0 && y >= 0 && x < size && y < size {
			m[y][x], fixed[y][x] = b, true
		}
	}
	ring := func(cx, cy, r int) {
		for dy := -r; dy <= r; dy++ {
			for dx := -r; dx <= r; dx++ {
				d := max(dx, -dx, dy, -dy)
				set(cx+dx, cy+dy, d != 2 && d != 4)
			}
		}
	}
	for i := range size {
		set(6, i, i%2 == 0)
		set(i, 6, i%2 == 0)
	}
	if v > 1 {
		c := size - 7
		for dy := -2; dy <= 2; dy++ {
			for dx := -2; dx <= 2; dx++ {
				set(c+dx, c+dy, max(dx, -dx, dy, -dy) != 1)
			}
		}
	}
	ring(3, 3, 4)
	ring(size-4, 3, 4)
	ring(3, size-4, 4)
	format := func(mask int) {
		d := 1<<3 | mask
		r := d
		for range 10 {
			r = r<<1 ^ (r>>9)*0x537
		}
		f := (d<<10 | r) ^ 0x5412
		b := func(i int) bool { return f>>i&1 == 1 }
		for i := range 6 {
			set(8, i, b(i))
		}
		set(8, 7, b(6))
		set(8, 8, b(7))
		set(7, 8, b(8))
		for i := 9; i < 15; i++ {
			set(14-i, 8, b(i))
		}
		for i := range 8 {
			set(size-1-i, 8, b(i))
		}
		for i := 8; i < 15; i++ {
			set(8, size-15+i, b(i))
		}
		set(8, size-8, true)
	}
	format(0)
	i := 0
	for right := size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for k := range size {
			y := k
			if (right+1)&2 == 0 {
				y = size - 1 - k
			}
			for _, x := range []int{right, right - 1} {
				if !fixed[y][x] {
					bit := i < len(bits) && bits[i]
					i++
					m[y][x] = bit != ((x+y)%2 == 0)
				}
			}
		}
	}
	return m, nil
}

func SVG(s string) (string, error) {
	m, err := qrMatrix(s)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	n := len(m) + 8
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img" aria-label="iPhone で読み取る QR コード"><path fill="#fff" d="M0 0h%dv%dH0z"/><path fill="#232a38" d="`, n, n, n, n)
	for y, row := range m {
		for x, on := range row {
			if on {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+4, y+4)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String(), nil
}
