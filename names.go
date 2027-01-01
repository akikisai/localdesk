package main

import (
	"crypto/rand"
	"encoding/base32"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"unicode/utf8"
)

func randID(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

var hashRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

func validHash(h string) bool { return hashRe.MatchString(h) }

// composeKana は、「か」と濁点に分かれた文字を「が」の 1 文字にまとめる。
// Mac と iPhone は分かれた文字で名前を送ることがあり、Windows では別の名前として扱われる。
func composeKana(s string) string {
	if !strings.ContainsAny(s, "\u3099\u309a") {
		return s
	}
	var out []rune
	for _, r := range s {
		if n := len(out); n > 0 {
			p := out[n-1]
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
	n = composeKana(strings.ToValidUTF8(n, "_"))
	n = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(badChars, r) {
			return '_'
		}
		return r
	}, n)
	n = strings.TrimLeft(strings.TrimSpace(n), ".")
	n = strings.TrimRight(n, ". ")
	if n == "" {
		n = "名称未設定"
	}
	if reserved.MatchString(n) {
		n = "_" + n
	}
	if ext := path.Ext(n); len(n) > 200 && len(ext) < 20 {
		stem := n[:200-len(ext)]
		for !utf8.ValidString(stem) {
			stem = stem[:len(stem)-1]
		}
		n = stem + ext
	}
	return n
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
	for _, seg := range strings.Split(p, "/") {
		if cleanName(seg) != seg {
			return false
		}
	}
	return filepath.IsLocal(filepath.FromSlash(p))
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
