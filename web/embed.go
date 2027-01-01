// Package web は、ブラウザーと窓に出す画面のファイルを持つ。
package web

import (
	"embed"
)

//go:embed *.html *.css *.js icon.png
var Files embed.FS
