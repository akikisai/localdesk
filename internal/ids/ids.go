// Package ids は、重ならない ID と、中身を表すハッシュの形を扱う。
package ids

import (
	"crypto/rand"
	"encoding/base32"
	"regexp"
	"strings"
)

func New(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

var hashRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

func ValidHash(h string) bool { return hashRe.MatchString(h) }
