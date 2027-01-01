package platform

import (
	"testing"
)

func TestParseMAC(t *testing.T) {
	for in, want := range map[string]string{
		"? (192.0.2.9) at 3a:1:b:cc:d:ee on en0 ifscope [ethernet]": "3a:01:0b:cc:0d:ee",
		"  192.0.2.9           3A-01-0B-CC-0D-EE     動的":            "3a:01:0b:cc:0d:ee",
		"? (192.0.2.9) at (incomplete) on en0 ifscope [ethernet]":   "",
	} {
		if got := parseMAC(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
