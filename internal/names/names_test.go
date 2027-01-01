package names

import (
	"strings"
	"testing"
)

func TestCompose(t *testing.T) {
	for in, want := range map[string]string{
		"か\u3099": "が", "ハ\u309a": "パ", "e\u0301te\u0301": "été", "\u1112\u1161\u11ab\u1100\u1173\u11af": "한글",
		"a\u0302\u0301": "ấ", "u\u0308\u030c": "ǚ", "и\u0306": "й", "普通.txt": "普通.txt", "\u0301": "\u0301", "あ\u3099": "あ\u3099",
	} {
		if got := Compose(in); got != want {
			t.Errorf("%q: %q want %q", in, got, want)
		}
		if got := Compose(want); got != want {
			t.Errorf("2 回目で変わる %q", want)
		}
	}
}

func FuzzCleanName(f *testing.F) {
	for _, s := range []string{"a.txt", "..", "CON", "con.txt", " . ", "a/b", "\xff", "é", strings.Repeat("x", 300), "a. ", "\u202e", "名前 .txt"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n := Clean(s)
		if n == "" || n != Clean(n) || strings.ContainsAny(n, badChars) || strings.HasPrefix(n, ".") || strings.HasSuffix(n, ".") || strings.HasSuffix(n, " ") || reserved.MatchString(n) {
			t.Fatalf("%q → %q → %q", s, n, Clean(n))
		}
		if !Ignored(n) && !ValidPath(n) {
			t.Fatalf("使えない名前 %q → %q", s, n)
		}
		if m := Numbered(n, 2); !Ignored(m) && !ValidPath(m) {
			t.Fatalf("使えない番号付き %q", m)
		}
	})
}

func TestNames(t *testing.T) {
	for in, want := range map[string]string{"か\u3099は\u309a.txt": "がぱ.txt", "a/b:c?.txt": "a_b_c_.txt", "CON.txt": "_CON.txt", "..": "名称未設定", "x. ": "x", "ハ\u309aタ\u3099ウ\u3099": "パダヴ"} {
		if got := Clean(in); got != want {
			t.Errorf("%q → %q、期待は %q", in, got, want)
		}
	}
	for _, bad := range []string{"", "..", "../x", "/x", "a//b", "a/../b", ".x", "a/.b", `a\b`} {
		if ValidPath(bad) {
			t.Errorf("%q が通った", bad)
		}
	}
}

func TestNumberedLongNames(t *testing.T) {
	// Mac で直に作った上限いっぱいの名前も、番号を付けられる。
	max := strings.Repeat("あ", 251) + ".txt"
	if got := Numbered(max, 12); len([]rune(got)) > 250 || !strings.HasSuffix(got, " (12).txt") {
		t.Fatal(got)
	}
	if got := Clean(strings.Repeat("😀", 200) + ".jpg"); !strings.HasSuffix(got, ".jpg") || len(got) > 1000 {
		t.Fatal(got)
	}
}
