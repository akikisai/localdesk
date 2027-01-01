package platform

import (
	"bytes"
	"image/png"

	"localdesk/internal/media"
)

// Icon は、窓とタスクバーに出す PNG の絵。Windows だけで使う。
var Icon []byte

// iconPNG は、絵を size の大きさに縮めた PNG を返す。
func iconPNG(src []byte, size int) ([]byte, error) {
	m, err := png.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	err = png.Encode(&buf, media.Shrink(m, size, false))
	return buf.Bytes(), err
}
