package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// 画面に出る日本語は、すべて英語と中国語がそろっている。
func TestWordsAreTranslated(t *testing.T) {
	b, _ := os.ReadFile("i18n.js")
	src := string(b)
	cut := strings.Index(src, "const SAID")
	words, said := src[:cut], src[cut:]
	entry := regexp.MustCompile(`(?m)^  '((?:[^'\\]|\\.)+)': \['((?:[^'\\]|\\.)+)', '((?:[^'\\]|\\.)+)'\],$`)
	holes := regexp.MustCompile(`\{\d\}`)
	ja := regexp.MustCompile(`[ぁ-んァ-ヶ一-龠]`)
	load := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, e := range entry.FindAllStringSubmatch(s, -1) {
			if m[e[1]] {
				t.Errorf("重なっている: %s", e[1])
			}
			m[e[1]] = true
			if regexp.MustCompile(`[ぁ-んァ-ヶ]`).MatchString(e[2] + e[3]) {
				t.Errorf("訳に日本語が残っている: %s", e[1])
			}
			for _, h := range holes.FindAllString(e[1], -1) {
				for _, v := range append(strings.Split(e[2], "|"), e[3]) {
					if !strings.Contains(v, h) && e[1] != "{0}月{1}日" && e[1] != "この{0}" {
						t.Errorf("値の抜け %s: %s", h, e[1])
					}
				}
			}
		}
		return m
	}
	w, sd := load(words), load(said)
	if len(w) < 150 || len(sd) < 50 {
		t.Fatal("読めていない", len(w), len(sd))
	}
	used := map[string]bool{}
	lit := regexp.MustCompile(`'((?:[^'\\]|\\.)*)'`)
	for _, f := range []string{"app.js", "tour.js", "docs.js", "reader.js", "join.js", "setup.js", "kind.js"} {
		b, _ := os.ReadFile(f)
		for i, l := range strings.Split(string(b), "\n") {
			if c := strings.TrimSpace(l); strings.HasPrefix(c, "//") {
				continue
			}
			if c := strings.Index(l, " // "); c >= 0 {
				l = l[:c]
			}
			if c := strings.Index(l, "/* "); c >= 0 {
				l = l[:c]
			}
			for _, m := range lit.FindAllStringSubmatchIndex(l, -1) {
				s := l[m[2]:m[3]]
				if !ja.MatchString(s) {
					continue
				}
				used[s] = true
				if !w[s] && !sd[s] {
					t.Errorf("%s:%d 訳が無い: %s", f, i+1, s)
				}
			}
		}
	}
	tag := regexp.MustCompile(`data-t>([^<]+)<|data-tp placeholder="([^"]+)"|data-ta aria-label="([^"]+)"`)
	for _, f := range []string{"index.html", "join.html", "setup.html"} {
		b, _ := os.ReadFile(f)
		for _, m := range tag.FindAllStringSubmatch(string(b), -1) {
			s := m[1] + m[2] + m[3]
			used[s] = true
			if !w[s] {
				t.Errorf("%s 訳が無い: %s", f, s)
			}
		}
		rest := tag.ReplaceAllString(string(b), "")
		if m := regexp.MustCompile(`[^<>]*[ぁ-んァ-ヶ一-龠][^<>]*`).FindString(rest); m != "" {
			t.Errorf("%s 切り替わらない文: %s", f, m)
		}
	}
	for s := range w {
		if !used[s] {
			t.Logf("使っていない訳: %s", s)
		}
	}
	// PC が返す知らせ。記録にだけ出るものは除く。
	inner := []string{"WebView2 ", "窓を作れない", "応答 %d", "別の PC が応答しました", "%s を取り込めません: %v", "LocalDesk を開けません", "短すぎる", "組の情報が無い", "縮小版を作れません", "転送先が正しくない", "長すぎる", "版が違う", "LocalDesk.exe が無い", "アドレスが長すぎます", "設定を読めない", "共有フォルダの記録を", "記録の保存に失敗"}
	files, _ := filepath.Glob("../internal/*/*.go")
	if len(files) < 20 {
		t.Fatal("PC 側のファイルを読めていない", len(files))
	}
	call := regexp.MustCompile(`(?:errors\.New|fmt\.Errorf|fail\(w, [^,]+,|fail|lanErr =|"failed",) ?\(?"((?:[^"\\]|\\.)*)"`)
next:
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f)
		for _, m := range call.FindAllStringSubmatch(string(b), -1) {
			s := m[1]
			if !ja.MatchString(s) {
				continue
			}
			skip := false
			for _, x := range inner {
				skip = skip || strings.HasPrefix(s, x)
			}
			if skip {
				continue
			}
			n := 0
			k := regexp.MustCompile(`%[swv]`).ReplaceAllStringFunc(s, func(string) string { n++; return "{" + string(rune('0'+n-1)) + "}" })
			if strings.HasSuffix(k, ": ") {
				k += "{0}"
			}
			if !sd[k] {
				t.Errorf("%s 訳が無い知らせ: %s", f, k)
				continue next
			}
		}
	}
}
