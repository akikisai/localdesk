package platform

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// Windows に付いている WebView2 を使い、LocalDesk の窓の中に画面を映す。
// 呼び出し方は WebView2.h の並びに合わせてあり、数字は関数の表の何番目かを表す。

const windowClass = "LocalDeskWindow"

var (
	user32  = syscall.NewLazyDLL("user32.dll")
	ole32   = syscall.NewLazyDLL("ole32.dll")
	shell32 = syscall.NewLazyDLL("shell32.dll")

	pRegisterClass  = user32.NewProc("RegisterClassExW")
	pCreateWindow   = user32.NewProc("CreateWindowExW")
	pDefWindowProc  = user32.NewProc("DefWindowProcW")
	pDestroyWindow  = user32.NewProc("DestroyWindow")
	pShowWindow     = user32.NewProc("ShowWindow")
	pSetForeground  = user32.NewProc("SetForegroundWindow")
	pFindWindow     = user32.NewProc("FindWindowW")
	pIsIconic       = user32.NewProc("IsIconic")
	pGetMessage     = user32.NewProc("GetMessageW")
	pTranslate      = user32.NewProc("TranslateMessage")
	pDispatch       = user32.NewProc("DispatchMessageW")
	pPostMessage    = user32.NewProc("PostMessageW")
	pPostQuit       = user32.NewProc("PostQuitMessage")
	pClientRect     = user32.NewProc("GetClientRect")
	pSetWindowPos   = user32.NewProc("SetWindowPos")
	pGetPlacement   = user32.NewProc("GetWindowPlacement")
	pSetPlacement   = user32.NewProc("SetWindowPlacement")
	pSetTimer       = user32.NewProc("SetTimer")
	pKillTimer      = user32.NewProc("KillTimer")
	pLoadCursor     = user32.NewProc("LoadCursorW")
	pMetrics        = user32.NewProc("GetSystemMetrics")
	pIconFromBits   = user32.NewProc("CreateIconFromResourceEx")
	pSystemDPI      = user32.NewProc("GetDpiForSystem")
	pDPIAwareness   = user32.NewProc("SetProcessDpiAwarenessContext")
	pOleInitialize  = ole32.NewProc("OleInitialize")
	pCoTaskMemFree  = ole32.NewProc("CoTaskMemFree")
	pShellExecute   = shell32.NewProc("ShellExecuteW")
	pGetModule      = syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW")
	pCreateBrush    = syscall.NewLazyDLL("gdi32.dll").NewProc("CreateSolidBrush")
	windowProcedure = syscall.NewCallback(windowProc)
)

type rect struct{ left, top, right, bottom int32 }

type wndClass struct {
	size, style                       uint32
	proc                              uintptr
	clsExtra, wndExtra                int32
	instance, icon, cursor, backgroun uintptr
	menu, name                        *uint16
	iconSmall                         uintptr
}

type message struct {
	hwnd     uintptr
	id       uint32
	w, l     uintptr
	time     uint32
	x, y     int32
	lPrivate uint32
}

// placement は、窓の位置と大きさ。次に開くときのために残す。
type placement struct {
	length, flags, show    uint32
	minX, minY, maxX, maxY int32
	normal                 rect
}

type guid struct {
	a    uint32
	b, c uint16
	d    [8]byte
}

var (
	iidUnknown    = guid{0, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidEnvDone    = guid{0x4e8a3389, 0xc9d8, 0x4bd2, [8]byte{0xb6, 0xb5, 0x12, 0x4f, 0xee, 0x6c, 0xc1, 0x4d}}
	iidCtlDone    = guid{0x6c4819f3, 0xc9b7, 0x4260, [8]byte{0x81, 0x27, 0xc9, 0xf5, 0xbd, 0xe7, 0xf6, 0x8c}}
	iidNewWindow  = guid{0xd4c185fe, 0xc81c, 0x4989, [8]byte{0x97, 0xaf, 0x2d, 0x3f, 0xa7, 0xab, 0x56, 0x51}}
	iidNavigating = guid{0x9adbe429, 0xf36d, 0x432b, [8]byte{0x9d, 0xdc, 0xf8, 0x88, 0x1f, 0xbd, 0x76, 0xe3}}
	iidFailed     = guid{0x79e0aea4, 0x990b, 0x42d9, [8]byte{0xaa, 0x1d, 0x0f, 0xcc, 0x2e, 0x5b, 0xc7, 0xf1}}
)

// com は、WebView2 から受け取る部品を表す。
type com struct{ table *[80]uintptr }

// call は、表の i 番目の関数を呼ぶ。引数に渡した変数は、呼び終わるまで動かない。
//
//go:uintptrescapes
func (o *com) call(i int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.table[i], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return hresult(r)
}

func hresult(r uintptr) error {
	if int32(r) < 0 {
		return fmt.Errorf("0x%08x", uint32(r))
	}
	return nil
}

// handler は、WebView2 に渡す受け口。a には結果の番号か送り主、b には受け取るものが入る。
type handler struct {
	table *[4]uintptr
	iid   guid
	run   func(a uintptr, b *com)
}

var handlerTable = [4]uintptr{
	syscall.NewCallback(func(h *handler, iid *guid, out *uintptr) uintptr {
		if out == nil {
			return 0x80004003
		}
		if *iid != iidUnknown && *iid != h.iid {
			*out = 0
			return 0x80004002
		}
		*out = uintptr(unsafe.Pointer(h))
		return 0
	}),
	// 受け口は view が持ち続けるので、数えなくてよい。
	syscall.NewCallback(func(*handler) uintptr { return 1 }),
	syscall.NewCallback(func(*handler) uintptr { return 1 }),
	syscall.NewCallback(func(h *handler, a uintptr, b *com) uintptr { h.run(a, b); return 0 }),
}

// view は、開いている窓。窓は 1 つだけ開く。
type view struct {
	hwnd     uintptr
	env      *com
	ctl      *com
	web      *com
	handlers []*handler
	err      error
}

var current *view

func (v *view) on(iid guid, run func(a uintptr, b *com)) uintptr {
	h := &handler{&handlerTable, iid, run}
	v.handlers = append(v.handlers, h)
	return uintptr(unsafe.Pointer(h))
}

func (v *view) abort(what string, err error) {
	if v.err == nil {
		v.err = fmt.Errorf("%s: %w", what, err)
	}
	pDestroyWindow.Call(v.hwnd)
}

func (v *view) fit() {
	if v.ctl == nil {
		return
	}
	var r rect
	pClientRect.Call(v.hwnd, uintptr(unsafe.Pointer(&r)))
	v.ctl.call(6, uintptr(unsafe.Pointer(&r)))
}

func text(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

// uriOf は、知らせに入っている行き先を返す。
func uriOf(args *com) string {
	var p *uint16
	if args.call(3, uintptr(unsafe.Pointer(&p))) != nil || p == nil {
		return ""
	}
	defer pCoTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	n := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(p), n*2)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(p, n))
}

func ours(uri string) bool {
	for _, p := range []string{"http://127.0.0.1:", "about:", "blob:http://127.0.0.1:", "data:"} {
		if strings.HasPrefix(uri, p) {
			return true
		}
	}
	return false
}

// browse は、LocalDesk の外のページを普段のブラウザーで開く。
func browse(uri string) {
	if strings.HasPrefix(uri, "https://") || strings.HasPrefix(uri, "http://") {
		pShellExecute.Call(0, uintptr(unsafe.Pointer(text("open"))), uintptr(unsafe.Pointer(text(uri))), 0, 0, 1)
	}
}

// webViewDLL は、Windows に入っている WebView2 の本体の場所を返す。
func webViewDLL() (string, error) {
	const key = `Software\Microsoft\EdgeUpdate\ClientState\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	for _, root := range []syscall.Handle{syscall.HKEY_LOCAL_MACHINE, syscall.HKEY_CURRENT_USER} {
		var k syscall.Handle
		if syscall.RegOpenKeyEx(root, text(key), 0, syscall.KEY_READ|0x200, &k) != nil {
			continue
		}
		var buf [1024]uint16
		n := uint32(len(buf)*2 - 2)
		err := syscall.RegQueryValueEx(k, text("EBWebView"), nil, nil, (*byte)(unsafe.Pointer(&buf[0])), &n)
		syscall.RegCloseKey(k)
		if err != nil {
			continue
		}
		p := filepath.Join(syscall.UTF16ToString(buf[:]), "EBWebView", "x64", "EmbeddedBrowserWebView.dll")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("WebView2 が入っていない")
}

func windowDir() string { return filepath.Join(os.Getenv("LocalAppData"), "LocalDesk") }

func icon(metric uintptr) uintptr {
	if len(Icon) == 0 {
		return 0
	}
	size, _, _ := pMetrics.Call(metric)
	b, err := iconPNG(Icon, int(size))
	if err != nil {
		return 0
	}
	h, _, _ := pIconFromBits.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 1, 0x00030000, size, size, 0)
	return h
}

func windowProc(hwnd, msg, w, l uintptr) uintptr {
	v := current
	if v != nil && (v.hwnd == hwnd || v.hwnd == 0) {
		switch msg {
		case 0x0005: // WM_SIZE。しまっている間は画面の動きも止める。
			if v.ctl != nil {
				shown := uintptr(1)
				if w == 1 {
					shown = 0
				}
				v.ctl.call(4, shown)
				if shown == 1 {
					v.fit()
				}
			}
		case 0x0003: // WM_MOVE
			if v.ctl != nil {
				v.ctl.call(23)
			}
		case 0x0007: // WM_SETFOCUS
			if v.ctl != nil {
				v.ctl.call(12, 0)
			}
			return 0
		case 0x02E0: // WM_DPICHANGED。倍率の違う画面へ移ったら、勧められた大きさに合わせる。
			r := *(**rect)(unsafe.Pointer(&l))
			pSetWindowPos.Call(hwnd, 0, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), 0x0014)
			return 0
		case 0x0113: // WM_TIMER。画面がいつまでも出ないときは、あきらめて別の開き方にする。
			pKillTimer.Call(hwnd, 1)
			if v.ctl == nil {
				v.abort("画面の用意", errors.New("WebView2 が応答しない"))
			}
			return 0
		case 0x0010: // WM_CLOSE
			p := placement{length: 44}
			if ok, _, _ := pGetPlacement.Call(hwnd, uintptr(unsafe.Pointer(&p))); ok != 0 {
				os.WriteFile(filepath.Join(windowDir(), "window.place"), (*[44]byte)(unsafe.Pointer(&p))[:], 0o600)
			}
			pDestroyWindow.Call(hwnd)
			return 0
		case 0x0002: // WM_DESTROY
			if v.ctl != nil {
				v.ctl.call(24)
				v.ctl = nil
			}
			pPostQuit.Call(0)
			return 0
		}
	}
	r, _, _ := pDefWindowProc.Call(hwnd, msg, w, l)
	return r
}

// ShowWindow は、すでに開いている LocalDesk の窓を前に出す。無ければ false を返す。
func ShowWindow() bool {
	h, _, _ := pFindWindow.Call(uintptr(unsafe.Pointer(text(windowClass))), 0)
	if h == 0 {
		return false
	}
	if small, _, _ := pIsIconic.Call(h); small != 0 {
		pShowWindow.Call(h, 9)
	}
	pSetForeground.Call(h)
	return true
}

// webWindow は、LocalDesk の窓を開き、閉じられるまで待つ。開けなければ理由を返す。
func webWindow(url string) error {
	dll, err := webViewDLL()
	if err != nil {
		return err
	}
	lib, err := syscall.LoadDLL(dll)
	if err != nil {
		return err
	}
	create, err := lib.FindProc("CreateWebViewEnvironmentWithOptionsInternal")
	if err != nil {
		return err
	}
	// 窓の知らせは、窓を作ったスレッドにだけ届く。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pOleInitialize.Call(0)
	if pDPIAwareness.Find() == nil {
		pDPIAwareness.Call(^uintptr(3)) // 画面ごとの倍率に合わせる（-4）
	}
	dpi := uintptr(96)
	if pSystemDPI.Find() == nil {
		dpi, _, _ = pSystemDPI.Call()
	}
	os.MkdirAll(windowDir(), 0o700)

	v := &view{}
	current = v
	defer func() { current = nil }()
	module, _, _ := pGetModule.Call(0)
	cursor, _, _ := pLoadCursor.Call(0, 32512)
	brush, _, _ := pCreateBrush.Call(0x00f3ede9)
	c := wndClass{proc: windowProcedure, instance: module, icon: icon(11), iconSmall: icon(49), cursor: cursor, backgroun: brush, name: text(windowClass)}
	c.size = uint32(unsafe.Sizeof(c))
	pRegisterClass.Call(uintptr(unsafe.Pointer(&c)))
	const auto = 0x80000000
	hwnd, _, err := pCreateWindow.Call(0, uintptr(unsafe.Pointer(text(windowClass))), uintptr(unsafe.Pointer(text("LocalDesk"))), 0x00CF0000,
		auto, auto, 1180*dpi/96, 780*dpi/96, 0, 0, module, 0)
	if hwnd == 0 {
		return fmt.Errorf("窓を作れない: %w", err)
	}
	v.hwnd = hwnd
	if !keepWindow(hwnd) {
		pDestroyWindow.Call(hwnd)
		return nil
	}
	defer keepWindow(0)
	shown := false
	if b, err := os.ReadFile(filepath.Join(windowDir(), "window.place")); err == nil && len(b) == 44 {
		p := *(*placement)(unsafe.Pointer(&b[0]))
		if p.length == 44 && p.normal.right-p.normal.left > 200 && p.normal.bottom-p.normal.top > 200 {
			if p.show != 3 {
				p.show = 1
			}
			ok, _, _ := pSetPlacement.Call(hwnd, uintptr(unsafe.Pointer(&p)))
			shown = ok != 0
		}
	}
	if !shown {
		pShowWindow.Call(hwnd, 1)
	}
	pSetForeground.Call(hwnd)
	pSetTimer.Call(hwnd, 1, 20000, 0)

	ready := v.on(iidCtlDone, func(hr uintptr, ctl *com) {
		if err := hresult(hr); err != nil || ctl == nil {
			v.abort("画面を作れない", errors.Join(err, errors.New("WebView2 の結果が無い")))
			return
		}
		if v.err != nil {
			ctl.call(24)
			return
		}
		ctl.call(1)
		v.ctl = ctl
		if err := ctl.call(25, uintptr(unsafe.Pointer(&v.web))); err != nil || v.web == nil {
			v.abort("画面を受け取れない", errors.Join(err, errors.New("WebView2 の結果が無い")))
			return
		}
		v.start(url)
	})
	made := v.on(iidEnvDone, func(hr uintptr, env *com) {
		if err := hresult(hr); err != nil || env == nil {
			v.abort("WebView2 を始められない", errors.Join(err, errors.New("WebView2 の結果が無い")))
			return
		}
		if v.err != nil {
			return
		}
		env.call(1)
		v.env = env
		if err := env.call(3, hwnd, ready); err != nil {
			v.abort("画面を作れない", err)
		}
	})
	r, _, _ := create.Call(1, 0, uintptr(unsafe.Pointer(text(filepath.Join(windowDir(), "webview")))), 0, made)
	if err := hresult(r); err != nil {
		v.abort("WebView2 を始められない", err)
	}
	var m message
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslate.Call(uintptr(unsafe.Pointer(&m)))
		pDispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
	runtime.KeepAlive(v)
	return v.err
}

// start は、画面の振る舞いを決めてから LocalDesk のページを開く。
func (v *view) start(url string) {
	var set *com
	if v.web.call(3, uintptr(unsafe.Pointer(&set))) == nil && set != nil {
		set.call(10, 0) // 左下に出る行き先の表示を消す
		set.call(2)
	}
	var token int64
	v.web.call(7, v.on(iidNavigating, func(_ uintptr, args *com) {
		if u := uriOf(args); u != "" && !ours(u) {
			args.call(8, 1)
			browse(u)
		}
	}), uintptr(unsafe.Pointer(&token)))
	v.web.call(44, v.on(iidNewWindow, func(_ uintptr, args *com) {
		if u := uriOf(args); u != "" && !ours(u) {
			args.call(6, 1)
			browse(u)
		}
	}), uintptr(unsafe.Pointer(&token)))
	v.web.call(25, v.on(iidFailed, func(_ uintptr, args *com) {
		var kind int32
		args.call(3, uintptr(unsafe.Pointer(&kind)))
		log.Println("画面が止まった:", kind)
		switch kind {
		case 0: // 本体ごと終わったので、この窓では続けられない。
			v.abort("画面", errors.New("WebView2 が終了した"))
		case 1:
			v.web.call(31)
		}
	}), uintptr(unsafe.Pointer(&token)))
	v.fit()
	v.ctl.call(4, 1)
	if err := v.web.call(5, uintptr(unsafe.Pointer(text(url)))); err != nil {
		v.abort("ページを開けない", err)
		return
	}
	v.ctl.call(12, 0)
}
