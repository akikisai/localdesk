package platform

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"localdesk/internal/media"
)

func HideDir(string) {}

var macUUID = regexp.MustCompile(`"IOPlatformUUID" = "([0-9A-Fa-f-]{36})"`)

func machineID() string {
	out, _ := exec.Command("/usr/sbin/ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output()
	if m := macUUID.FindSubmatch(out); m != nil {
		return string(m[1])
	}
	return ""
}

// StayAwake は、しばらくの間だけ自動のスリープを止める。続ける間は 30 秒ごとに呼ぶ。
func StayAwake() {
	c := exec.Command("/usr/bin/caffeinate", "-i", "-t", "40")
	if c.Start() == nil {
		go c.Wait()
	}
}

// FreeSpace は、空き容量を返す。分からなければ -1 を返す。
func FreeSpace(dir string) int64 {
	var s syscall.Statfs_t
	if syscall.Statfs(dir, &s) != nil {
		return -1
	}
	return int64(s.Bavail) * int64(s.Bsize)
}

func TuneMulticast(c *net.UDPConn) {
	if rc, err := c.SyscallConn(); err == nil {
		rc.Control(func(fd uintptr) {
			// 同じ Mac のブラウザーからも localdesk.local を開けるように、自分にも届ける。
			syscall.SetsockoptByte(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_LOOP, 1)
			syscall.SetsockoptByte(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_TTL, 255)
			syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1)
		})
	}
}

// MAC は、同じ Wi-Fi にいる機器の番号を返す。分からなければ空を返す。
func MAC(ip string) string {
	out, _ := exec.Command("/usr/sbin/arp", "-n", ip).Output()
	return parseMAC(string(out))
}

// DocumentsDir は、書類フォルダと、それが iCloud と同期しているかを返す。
func DocumentsDir(home string) (string, bool) {
	_, err := os.Lstat(filepath.Join(home, "Library/Mobile Documents/com~apple~CloudDocs/Documents"))
	return filepath.Join(home, "Documents"), err == nil
}

func PickFolder(prompt string) (string, error) {
	out, err := exec.Command("osascript", "-e", `POSIX path of (choose folder with prompt "`+prompt+`")`).Output()
	if err != nil {
		return "", errors.New("選択をキャンセルしました")
	}
	return filepath.Clean(strings.TrimSpace(string(out))), nil
}

func Reveal(p string, selectIt bool) error {
	if selectIt {
		return exec.Command("open", "-R", p).Run()
	}
	return exec.Command("open", p).Run()
}

// OSThumb は、Mac に付属のコマンドで HEIC、動画、PDF の縮小版を作る。
func OSThumb(ctx context.Context, f *os.File, ext, out string, size int) error {
	dir, err := os.MkdirTemp("", "localdesk")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	// 付属のコマンドは拡張子で種類を見分けるので、元の拡張子を付けた写しを渡す。
	in := filepath.Join(dir, "in"+ext)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := os.Link(f.Name(), in); err != nil {
		w, err := os.Create(in)
		if err != nil {
			return err
		}
		_, err = io.Copy(w, f)
		w.Close()
		if err != nil {
			return err
		}
	}
	t, _ := media.Type(ext)
	if strings.HasPrefix(t, "image/") {
		return exec.CommandContext(ctx, "sips", "-s", "format", "jpeg", "-Z", strconv.Itoa(size), in, "--out", out).Run()
	}
	if err := exec.CommandContext(ctx, "qlmanage", "-t", "-s", strconv.Itoa(size), "-o", dir, in).Run(); err != nil {
		return err
	}
	return exec.CommandContext(ctx, "sips", "-s", "format", "jpeg", in+".png", "--out", out).Run()
}

func OpenWindow(string) bool { return false }

func ShowWindow() bool { return false }

// CloseWindow は、Mac では窓のアプリが自分で閉じるので、何もしない。
func CloseWindow() {}

// クリップボードは、付属の osascript から AppKit を呼んで扱う。
// LOCALDESK_CLIP は、確認のときに利用者のクリップボードを書き換えないための別名。
const clipJS = `ObjC.import('AppKit');
const env = $.NSProcessInfo.processInfo.environment.objectForKey('LOCALDESK_CLIP');
const pb = env.isNil() ? $.NSPasteboard.generalPasteboard : $.NSPasteboard.pasteboardWithName(env);
`

func SetClipFiles(paths []string) error {
	script := clipJS + `function run(a) {
  pb.clearContents;
  return pb.writeObjects($(a.map(p => $.NSURL.fileURLWithPath(p)))) ? '' : 'NG';
}`
	out, err := exec.Command("osascript", append([]string{"-l", "JavaScript", "-e", script}, paths...)...).Output()
	if err != nil || strings.TrimSpace(string(out)) != "" {
		return errors.New("コピーできませんでした")
	}
	return nil
}

// ClipFiles は、クリップボードにあるファイルの場所を返す。画像だけがあるときは img に書き出す。
func ClipFiles(img string) ([]string, error) {
	script := clipJS + `function run(a) {
  const out = [], items = pb.pasteboardItems;
  for (let i = 0; !items.isNil() && i < items.count; i++) {
    const s = items.objectAtIndex(i).stringForType('public.file-url');
    if (!s.isNil()) out.push(ObjC.unwrap($.NSURL.URLWithString(s).path));
  }
  if (!out.length) {
    let d = pb.dataForType('public.png');
    if (d.isNil()) {
      const t = pb.dataForType('public.tiff');
      if (!t.isNil()) d = $.NSBitmapImageRep.imageRepWithData(t).representationUsingTypeProperties(4, $({}));
    }
    if (!d.isNil() && d.writeToFileAtomically(a[0], true)) out.push(a[0]);
  }
  return JSON.stringify(out);
}`
	out, err := exec.Command("osascript", "-l", "JavaScript", "-e", script, img).Output()
	var list []string
	if err != nil || json.Unmarshal(out, &list) != nil {
		return nil, errors.New("クリップボードを読み込めませんでした")
	}
	return list, nil
}

// OSPages は、PDF の全ページの大きさを返し、from から count ページ分を画像にする。
func OSPages(ctx context.Context, pdf, dir string, from, count, width int) ([][2]float64, error) {
	script := `ObjC.import('PDFKit'); ObjC.import('AppKit');
function run(a) {
  const d = $.PDFDocument.alloc.initWithURL($.NSURL.fileURLWithPath(a[0]));
  if (d.isNil() || d.isLocked) return '[]';
  const from = +a[2], to = Math.min(from + +a[3], d.pageCount), w = +a[4], out = [];
  for (let i = 0; i < d.pageCount; i++) {
    const p = d.pageAtIndex(i), s = p.boundsForBox(1).size;
    out.push(p.rotation % 180 ? [s.height, s.width] : [s.width, s.height]);
  }
  for (let i = from; i < to; i++) {
    const k = Math.min(w / out[i][0], 8000 / out[i][1]);
    const m = d.pageAtIndex(i).thumbnailOfSizeForBox($.NSMakeSize(out[i][0] * k, out[i][1] * k), 1);
    $.NSBitmapImageRep.imageRepWithData(m.TIFFRepresentation).representationUsingTypeProperties(3, $({ NSImageCompressionFactor: 0.85 })).writeToFileAtomically(a[1] + '/p' + i + '-' + w + '.jpg', true);
  }
  return JSON.stringify(out);
}`
	out, err := exec.CommandContext(ctx, "osascript", "-l", "JavaScript", "-e", script, pdf, dir, strconv.Itoa(from), strconv.Itoa(count), strconv.Itoa(width)).Output()
	if err != nil {
		return nil, err
	}
	var sizes [][2]float64
	return sizes, json.Unmarshal(out, &sizes)
}

// OSDoc は、Office などの書類を Quick Look で変換し、dir に Preview.html か Preview.pdf を置く。
func OSDoc(ctx context.Context, in, dir string) error {
	if err := exec.CommandContext(ctx, "qlmanage", "-p", "-o", dir, in).Run(); err != nil {
		return err
	}
	made := in + ".qlpreview"
	items, err := os.ReadDir(made)
	if err != nil {
		return err
	}
	for _, it := range items {
		if err := os.Rename(filepath.Join(made, it.Name()), filepath.Join(dir, it.Name())); err != nil {
			return err
		}
	}
	return nil
}

func ClipText() string {
	c := exec.Command("/usr/bin/pbpaste", "-Prefer", "txt")
	c.Env = append(os.Environ(), "LC_CTYPE=UTF-8")
	b, _ := c.Output()
	return strings.ToValidUTF8(string(b), "")
}
