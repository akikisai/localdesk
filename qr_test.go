package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const readQR = `
import CoreImage
let d = CIDetector(ofType: CIDetectorTypeQRCode, context: nil, options: nil)!
for p in CommandLine.arguments.dropFirst() {
  let f = d.features(in: CIImage(contentsOf: URL(fileURLWithPath: p))!)
  print((f.first as? CIQRCodeFeature)?.messageString ?? "")
}`

// 自作の QR コードを、Apple の読み取り機能で読めるかを見る。
func TestQRIsReadable(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("Mac だけで確かめる")
	}
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "r.swift"), []byte(readQR), 0o600)
	urls := []string{"http://10.0.0.2", "http://192.168.1.10/setup", "http://192.168.100.123:8080/setup", "http://192.168.100.123:8080/setup?" + strings.Repeat("a", 30), "http://192.168.100.123:8080/setup?" + strings.Repeat("b", 60)}
	args := []string{filepath.Join(d, "r.swift")}
	for i, u := range urls {
		m, err := qrMatrix(u)
		if err != nil {
			t.Fatal(err)
		}
		const z, q = 8, 4
		n := (len(m) + 2*q) * z
		var b strings.Builder
		fmt.Fprintf(&b, "P5 %d %d 255\n", n, n)
		for y := range n {
			for x := range n {
				mx, my := x/z-q, y/z-q
				if mx >= 0 && my >= 0 && mx < len(m) && my < len(m) && m[my][mx] {
					b.WriteByte(0)
				} else {
					b.WriteByte(255)
				}
			}
		}
		p := filepath.Join(d, fmt.Sprint(i))
		os.WriteFile(p+".pgm", []byte(b.String()), 0o600)
		if out, err := exec.Command("sips", "-s", "format", "png", p+".pgm", "--out", p+".png").CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
		args = append(args, p+".png")
	}
	out, err := exec.Command("swift", args...).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != strings.Join(urls, "\n") {
		t.Fatalf("%v\n%s", err, out)
	}
}
