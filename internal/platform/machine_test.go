package platform

import (
	"strings"
	"testing"
)

func TestMachine(t *testing.T) {
	a := Machine("/a")
	if len(a) != 32 || a != Machine("/a") || a == Machine("/b") {
		t.Fatal("目印が決まらない", a)
	}
	if id := machineID(); len(id) < 30 || strings.ContainsAny(id, "\" =") {
		t.Fatal("機械の番号を読めていない", len(id))
	}
}
