package platform

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"localdesk/internal/media"
)

func quiet(c *exec.Cmd) *exec.Cmd {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return c
}

// regString は、レジストリの文字列を返す。無ければ空を返す。
func regString(root syscall.Handle, key, name string, view uint32) string {
	var k syscall.Handle
	if syscall.RegOpenKeyEx(root, text(key), 0, syscall.KEY_READ|view, &k) != nil {
		return ""
	}
	defer syscall.RegCloseKey(k)
	var buf [1024]uint16
	n := uint32(len(buf)*2 - 2)
	if syscall.RegQueryValueEx(k, text(name), nil, nil, (*byte)(unsafe.Pointer(&buf[0])), &n) != nil {
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}

func machineID() string {
	return regString(syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Microsoft\Cryptography`, "MachineGuid", 0x100)
}

var execState = syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// StayAwake は、自動のスリープまでの時間を数え直させる。続ける間は 30 秒ごとに呼ぶ。
func StayAwake() { execState.Call(1) }

var diskFree = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")

// FreeSpace は、空き容量を返す。分からなければ -1 を返す。
func FreeSpace(dir string) int64 {
	var free int64
	u, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return -1
	}
	if ok, _, _ := diskFree.Call(uintptr(unsafe.Pointer(u)), uintptr(unsafe.Pointer(&free)), 0, 0); ok == 0 {
		return -1
	}
	return free
}

func HideDir(p string) {
	if u, err := syscall.UTF16PtrFromString(p); err == nil {
		syscall.SetFileAttributes(u, syscall.FILE_ATTRIBUTE_HIDDEN|syscall.FILE_ATTRIBUTE_DIRECTORY)
	}
}

func TuneMulticast(c *net.UDPConn) {
	if rc, err := c.SyscallConn(); err == nil {
		rc.Control(func(fd uintptr) {
			h := syscall.Handle(fd)
			syscall.SetsockoptInt(h, syscall.IPPROTO_IP, syscall.IP_MULTICAST_LOOP, 1)
			syscall.SetsockoptInt(h, syscall.IPPROTO_IP, syscall.IP_MULTICAST_TTL, 255)
			syscall.SetsockoptInt(h, syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1)
		})
	}
}

// MAC は、同じ Wi-Fi にいる機器の番号を返す。分からなければ空を返す。
func MAC(ip string) string {
	out, _ := quiet(exec.Command("arp", "-a", ip)).Output()
	return parseMAC(string(out))
}

// DocumentsDir は、ドキュメントと、それが OneDrive の中にあるかを返す。
// ドキュメントは別の場所に移せるので、決め打ちせず Windows に尋ねる。
func DocumentsDir(string) (string, bool) {
	script := `[Console]::OutputEncoding=[Text.Encoding]::UTF8; [Environment]::GetFolderPath('MyDocuments')`
	out, err := quiet(exec.Command("powershell", "-NoProfile", "-Command", script)).Output()
	p := strings.TrimSpace(string(out))
	if err != nil || !filepath.IsAbs(p) {
		return "", false
	}
	return p, strings.Contains(strings.ToLower(p), `\onedrive`)
}

func PickFolder(prompt string) (string, error) {
	script := `[Console]::OutputEncoding=[Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms
$top = New-Object System.Windows.Forms.Form -Property @{TopMost=$true}
$d = New-Object System.Windows.Forms.FolderBrowserDialog
$d.Description = '` + prompt + `'
if ($d.ShowDialog($top) -eq 'OK') { $d.SelectedPath }`
	out, err := quiet(exec.Command("powershell", "-NoProfile", "-STA", "-Command", script)).Output()
	p := strings.TrimSpace(string(out))
	if err != nil || p == "" {
		return "", errors.New("選択をキャンセルしました")
	}
	return filepath.Clean(p), nil
}

func Reveal(p string, selectIt bool) error {
	c := exec.Command("explorer.exe")
	line := `explorer.exe "` + p + `"`
	if selectIt {
		line = `explorer.exe /select,"` + p + `"`
	}
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: line}
	return c.Start()
}

func OSThumb(context.Context, *os.File, string, string, int) error { return media.ErrNoThumb }

// 開いている窓。更新で起動し直すときに閉じる。
var (
	windowMu sync.Mutex
	window   *os.Process // Edge で開いたとき
	hwnd     uintptr     // LocalDesk の窓で開いたとき
	closing  bool
)

// keepWindow は、開いた窓を覚える。0 なら忘れる。閉じる途中なら false を返す。
func keepWindow(h uintptr) bool {
	windowMu.Lock()
	defer windowMu.Unlock()
	hwnd = h
	return !closing
}

func windowProfile() string { return filepath.Join(os.Getenv("LocalAppData"), "LocalDesk", "window") }

// windowOpen は、専用のプロファイルの Edge が動いているかを返す。Edge は動いている間だけ lockfile を置く。
func windowOpen() bool {
	_, err := os.Stat(filepath.Join(windowProfile(), "lockfile"))
	return err == nil
}

// CloseWindow は、OpenWindow で開いた窓を閉じ、終わりきるまで待つ。
func CloseWindow() {
	windowMu.Lock()
	closing = true
	if window != nil {
		window.Kill()
	}
	if hwnd != 0 {
		pPostMessage.Call(hwnd, 0x0010, 0, 0)
	}
	windowMu.Unlock()
	for range 50 {
		windowMu.Lock()
		open := hwnd != 0
		windowMu.Unlock()
		if !open && !windowOpen() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// OpenWindow は、LocalDesk の窓を開き、閉じられるまで待つ。WebView2 を使えない PC では Edge で開く。
func OpenWindow(url string) bool {
	err := webWindow(url)
	windowMu.Lock()
	stop := closing
	windowMu.Unlock()
	if err == nil || stop {
		return !stop
	}
	// 画面に出さないので、理由はファイルに残す。
	os.WriteFile(filepath.Join(windowDir(), "window.log"), []byte(time.Now().Format(time.DateTime)+" "+err.Error()+"\r\n"), 0o600)
	return openEdge(url)
}

// openEdge は、Edge をアプリの窓として開き、閉じられるまで待つ。
// 専用のプロファイルを使うので、普段の Edge が開いていても窓を閉じたことが分かる。
func openEdge(url string) bool {
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
		exe := filepath.Join(os.Getenv(env), "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(exe); err != nil {
			continue
		}
		c := exec.Command(exe, "--app="+url, "--user-data-dir="+windowProfile(), "--no-first-run", "--hide-crash-restore-bubble", "--no-default-browser-check", "--window-size=1180,780")
		windowMu.Lock()
		if closing {
			windowMu.Unlock()
			return false
		}
		err := c.Start()
		if err == nil {
			window = c.Process
		}
		windowMu.Unlock()
		if err == nil {
			err = c.Wait()
		}
		windowMu.Lock()
		stop := closing
		windowMu.Unlock()
		if stop {
			return false
		}
		if err == nil {
			// 前の窓が残っていると、そちらに引き継いですぐに終わる。すべて閉じるまで待つ。
			for windowOpen() {
				time.Sleep(time.Second)
			}
			return true
		}
	}
	quiet(exec.Command("rundll32", "url.dll,FileProtocolHandler", url)).Start()
	return false
}

func SetClipFiles(paths []string) error {
	f, err := os.CreateTemp("", "localdesk")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	f.WriteString(strings.Join(paths, "\r\n"))
	f.Close()
	script := `$ErrorActionPreference='Stop'
Add-Type -AssemblyName System.Windows.Forms
$c = New-Object System.Collections.Specialized.StringCollection
Get-Content -LiteralPath $env:LOCALDESK_LIST -Encoding UTF8 | ForEach-Object { [void]$c.Add($_) }
[System.Windows.Forms.Clipboard]::SetFileDropList($c)`
	c := quiet(exec.Command("powershell", "-NoProfile", "-STA", "-Command", script))
	c.Env = append(os.Environ(), "LOCALDESK_LIST="+f.Name())
	if c.Run() != nil {
		return errors.New("コピーできませんでした")
	}
	return nil
}

// ClipFiles は、クリップボードにあるファイルの場所を返す。画像だけがあるときは img に書き出す。
func ClipFiles(img string) ([]string, error) {
	script := `$ErrorActionPreference='Stop'
[Console]::OutputEncoding=[Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms,System.Drawing
$f = [System.Windows.Forms.Clipboard]::GetFileDropList()
if ($f.Count) { $f } elseif ([System.Windows.Forms.Clipboard]::ContainsImage()) {
  [System.Windows.Forms.Clipboard]::GetImage().Save($env:LOCALDESK_IMG, [System.Drawing.Imaging.ImageFormat]::Png)
  $env:LOCALDESK_IMG
}`
	c := quiet(exec.Command("powershell", "-NoProfile", "-STA", "-Command", script))
	c.Env = append(os.Environ(), "LOCALDESK_IMG="+img)
	out, err := c.Output()
	if err != nil {
		return nil, errors.New("クリップボードを読み込めませんでした")
	}
	var list []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(strings.TrimPrefix(l, "\ufeff")); l != "" {
			list = append(list, l)
		}
	}
	return list, nil
}

// OSPages は、PDF の全ページの大きさを返し、from から count ページ分を画像にする。
func OSPages(ctx context.Context, pdf, dir string, from, count, width int) ([][2]float64, error) {
	script := `$ErrorActionPreference='Stop'
Add-Type -AssemblyName System.Runtime.WindowsRuntime,System.Drawing
$m = [System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 }
$op = @($m | Where-Object { $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation` + "`" + `1' })[0]
$ac = @($m | Where-Object { $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncAction' })[0]
function Get-Result($o, $t) { $k = $op.MakeGenericMethod($t).Invoke($null, @($o)); $k.Wait(); $k.Result }
[void][Windows.Storage.StorageFile,Windows.Storage,ContentType=WindowsRuntime]
[void][Windows.Data.Pdf.PdfDocument,Windows.Data.Pdf,ContentType=WindowsRuntime]
[void][Windows.Data.Pdf.PdfPageRenderOptions,Windows.Data.Pdf,ContentType=WindowsRuntime]
$f = Get-Result ([Windows.Storage.StorageFile]::GetFileFromPathAsync($env:LD_PDF)) ([Windows.Storage.StorageFile])
$d = Get-Result ([Windows.Data.Pdf.PdfDocument]::LoadFromFileAsync($f)) ([Windows.Data.Pdf.PdfDocument])
$c = [Globalization.CultureInfo]::InvariantCulture
$s = for ($i = 0; $i -lt $d.PageCount; $i++) { $p = $d.GetPage($i); '[' + $p.Size.Width.ToString($c) + ',' + $p.Size.Height.ToString($c) + ']'; $p.Dispose() }
$from = [int]$env:LD_FROM; $w = [int]$env:LD_WIDTH
for ($i = $from; $i -lt [Math]::Min($from + [int]$env:LD_COUNT, $d.PageCount); $i++) {
  $p = $d.GetPage($i)
  $o = New-Object Windows.Data.Pdf.PdfPageRenderOptions
  $o.DestinationWidth = [uint32][Math]::Min($w, 8000 * $p.Size.Width / $p.Size.Height)
  $n = Join-Path $env:LD_OUT ('p' + $i + '-' + $w)
  $fs = [IO.File]::Create($n + '.png')
  $ac.Invoke($null, @($p.RenderToStreamAsync([System.IO.WindowsRuntimeStreamExtensions]::AsRandomAccessStream($fs), $o))).Wait()
  $fs.Dispose(); $p.Dispose()
  $g = [Drawing.Image]::FromFile($n + '.png'); $g.Save($n + '.jpg', [Drawing.Imaging.ImageFormat]::Jpeg); $g.Dispose()
}
'[' + ($s -join ',') + ']'`
	c := quiet(exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", script))
	c.Env = append(os.Environ(), "LD_PDF="+pdf, "LD_OUT="+dir, "LD_FROM="+strconv.Itoa(from), "LD_COUNT="+strconv.Itoa(count), "LD_WIDTH="+strconv.Itoa(width))
	out, err := c.Output()
	if err != nil {
		return nil, err
	}
	var sizes [][2]float64
	return sizes, json.Unmarshal(out, &sizes)
}

// Windows には Office の書類を変換する付属の機能が無いので、Mac に頼む。
func OSDoc(context.Context, string, string) error { return media.ErrNoThumb }

func ClipText() string {
	script := `[Console]::OutputEncoding=[Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms
[Console]::Write([System.Windows.Forms.Clipboard]::GetText())`
	b, _ := quiet(exec.Command("powershell", "-NoProfile", "-STA", "-Command", script)).Output()
	return strings.ToValidUTF8(string(b), "")
}
