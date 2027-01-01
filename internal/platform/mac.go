// Package platform は、OS ごとに違う操作（窓、クリップボード、書類フォルダ、縮小表示）をまとめる。
package platform

import (
	"regexp"
	"strings"
)

var macPart = regexp.MustCompile(`(?i)\b[0-9a-f]{1,2}(?:[:-][0-9a-f]{1,2}){5}\b`)

// parseMAC は、arp の出力から機器の番号を取り出す。Mac は桁頭の 0 を省くので、2 桁にそろえる。
func parseMAC(out string) string {
	m := macPart.FindString(out)
	if m == "" {
		return ""
	}
	p := strings.FieldsFunc(strings.ToLower(m), func(r rune) bool { return r == ':' || r == '-' })
	for i := range p {
		if len(p[i]) == 1 {
			p[i] = "0" + p[i]
		}
	}
	return strings.Join(p, ":")
}
