package platform

import (
	"crypto/sha256"
	"encoding/hex"
)

// Machine は、アプリを入れ直しても変わらない、この機械と利用者の目印を返す。分からなければ空を返す。
// 機械の番号そのものは、ほかの PC に渡さない。home を混ぜるのは、1 台を何人かで使うときに区別するため。
func Machine(home string) string {
	id := machineID()
	if id == "" {
		return ""
	}
	h := sha256.Sum256([]byte("LocalDesk\n" + id + "\n" + home))
	return hex.EncodeToString(h[:16])
}
