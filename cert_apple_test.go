package main

import (
	"encoding/pem"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// iPhone と同じ検証の仕組みを持つ Mac の security コマンドで、名前の制限付きの証明書が通るかを見る。
func TestAppleAcceptsCert(t *testing.T) {
	if _, err := exec.LookPath("security"); err != nil {
		t.Skip("security コマンドが無い")
	}
	g, err := newGroup()
	if err != nil {
		t.Fatal(err)
	}
	c, err := g.leaf([]net.IP{net.IPv4(192, 168, 1, 5)})
	if err != nil {
		t.Fatal(err)
	}
	d := t.TempDir()
	write := func(n string, der []byte) string {
		p := filepath.Join(d, n)
		os.WriteFile(p, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
		return p
	}
	leaf, ca := write("leaf.pem", c.Certificate[0]), write("ca.pem", g.CACert)
	for _, tc := range []struct {
		host string
		ok   bool
	}{{hostName, true}, {"192.168.1.5", true}, {"example.com", false}} {
		out, err := exec.Command("security", "verify-cert", "-c", leaf, "-r", ca, "-p", "ssl", "-n", tc.host, "-s", tc.host, "-L").CombinedOutput()
		if (err == nil) != tc.ok {
			t.Errorf("%s: err=%v %s", tc.host, err, out)
		}
	}
	if out, err := exec.Command("plutil", "-lint", writeRaw(d, g.profile())).CombinedOutput(); err != nil {
		t.Errorf("profile: %s", out)
	}
}

func writeRaw(d string, b []byte) string {
	p := filepath.Join(d, "p.mobileconfig")
	os.WriteFile(p, b, 0o600)
	return p
}
