package main

import (
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

func randID(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

var hashRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

func validHash(h string) bool { return hashRe.MatchString(h) }

// compose は、「か」と濁点のように分かれた文字を 1 文字にまとめる。かな、ハングル、欧文の記号付きの文字が対象。
// Mac と iPhone は分かれた文字で名前を送ることがあり、Windows では別の名前として扱われる。
func compose(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool {
		return r >= 0x300 && r < 0x370 || r >= 0x1161 && r < 0x11c3 || r == 0x3099 || r == 0x309a
	}) {
		return s
	}
	var out []rune
	for _, r := range s {
		if n := len(out); n > 0 {
			p := out[n-1]
			if c, ok := composeMap[[2]rune{p, r}]; ok {
				out[n-1] = c
				continue
			}
			// ハングルは、初声、中声、終声から計算で求まる。
			if p >= 0x1100 && p < 0x1113 && r >= 0x1161 && r < 0x1176 {
				out[n-1] = 0xac00 + ((p-0x1100)*21+(r-0x1161))*28
				continue
			}
			if p >= 0xac00 && p < 0xd7a4 && (p-0xac00)%28 == 0 && r > 0x11a7 && r < 0x11c3 {
				out[n-1] = p + r - 0x11a7
				continue
			}
			if r == 0x3099 {
				if c, ok := voiced(p); ok {
					out[n-1] = c
					continue
				}
			}
			if r == 0x309a && ((p >= 'は' && p <= 'ほ' && (p-'は')%3 == 0) || (p >= 'ハ' && p <= 'ホ' && (p-'ハ')%3 == 0)) {
				out[n-1] = p + 2
				continue
			}
		}
		out = append(out, r)
	}
	return string(out)
}

func voiced(p rune) (rune, bool) {
	switch p {
	case 'う':
		return 'ゔ', true
	case 'ウ':
		return 'ヴ', true
	case 'ゝ', 'ヽ':
		return p + 1, true
	}
	base := p
	if p >= 'ァ' && p <= 'ヶ' {
		base = p - 0x60
	}
	if strings.ContainsRune("かきくけこさしすせそたちつてとはひふへほ", base) {
		return p + 1, true
	}
	return 0, false
}

const badChars = `<>:"/\|?*`

var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\..*)?$`)

// cleanName は、Mac と Windows の両方で使える名前に直す。
func cleanName(n string) string {
	// 先頭や末尾を削ると、次に削るべき文字が出てくることがあるので、変わらなくなるまで繰り返す。
	for range 50 {
		c := cleanOnce(n)
		if c == n {
			break
		}
		n = c
	}
	return n
}

func cleanOnce(n string) string {
	n = compose(strings.ToValidUTF8(n, "_"))
	n = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(badChars, r) {
			return '_'
		}
		return r
	}, n)
	n = strings.TrimFunc(n, func(r rune) bool { return r == '.' || unicode.IsSpace(r) })
	if n == "" {
		n = "名称未設定"
	}
	if reserved.MatchString(n) {
		n = "_" + n
	}
	return withSuffix(n, "")
}

// nameMax は、あとから「(2)」などを足しても OS の上限（255 文字）に収まる長さ。
const nameMax = 200

// withSuffix は、拡張子の前に suffix を足す。長すぎる名前は、拡張子の手前を切り詰める。
func withSuffix(p, suffix string) string {
	dir, name := path.Split(p)
	ext := path.Ext(name)
	if len(ext) >= 20 {
		ext = ""
	}
	stem := []rune(strings.TrimSuffix(name, ext))
	limit := nameMax
	if suffix != "" {
		limit = 250
	}
	for len(stem) > 1 && len(utf16.Encode(stem))+len(utf16.Encode([]rune(suffix+ext))) > limit {
		stem = stem[:len(stem)-1]
	}
	return dir + strings.TrimRight(string(stem), " ") + suffix + ext
}

func numbered(p string, i int) string { return withSuffix(p, fmt.Sprintf(" (%d)", i)) }

// portable は、Mac と Windows のどちらでも作れる名前かを返す。
func portable(p string) bool { return portableName(p) == p }

func portableName(p string) string {
	segs := strings.Split(p, "/")
	for i := range segs {
		segs[i] = cleanName(segs[i])
	}
	return strings.Join(segs, "/")
}

// validPath は、共有フォルダの中だけを指す相対パスかを返す。
func validPath(p string) bool {
	if p == "" || p == "." || len(p) > 1000 || !utf8.ValidString(p) || path.Clean(p) != p || strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\\x00") {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if ignored(seg) {
			return false
		}
	}
	return true
}

// usableHere は、この PC の OS で作れる名前かを返す。
func usableHere(p string) bool {
	if runtime.GOOS != "windows" {
		return true
	}
	return portable(p) && filepath.IsLocal(filepath.FromSlash(p))
}

// ignored は、共有しない名前かを返す。先頭がドットの名前は OS やツールの管理用なので外す。
func ignored(name string) bool {
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$") || name == "Icon\r" {
		return true
	}
	switch strings.ToLower(name) {
	case "thumbs.db", "desktop.ini":
		return true
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".crdownload", ".part", ".download":
		return true
	}
	return false
}
