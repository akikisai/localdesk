// Package media は、画像と書類の種類を見分け、縮小版を作る。
package media

import (
	"errors"
	"strings"
)

// ErrNoThumb は、この PC では縮小版や変換した書類を作れないことを表す。
var ErrNoThumb = errors.New("縮小版を作れません")

// Type は、画面の中でそのまま開いてよい種類を返す。
// HTML や SVG は中のスクリプトが共有フォルダの権限で動くので、必ず保存扱いにする。
func Type(ext string) (string, bool) {
	t, ok := map[string]string{
		".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp",
		".heic": "image/heic", ".heif": "image/heif", ".avif": "image/avif", ".bmp": "image/bmp",
		".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm",
		".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".wav": "audio/wav", ".aac": "audio/aac",
		".pdf": "application/pdf",
	}[strings.ToLower(ext)]
	return t, ok
}
