// Package update は、公開された新しい版を見つけて、いまのアプリと入れ替える。
package update

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Version は、組み立てのときに入れる。手元で動かしたときは空で、更新を確認しない。
var Version = ""

// Source は、配布元のリポジトリ。
const Source = "https://github.com/akikisai/localdesk"

const (
	workPrefix = ".localdesk-update-"
	maxSize    = 300 << 20
)

// View は、画面に見せる更新の状態。State は、空、download、restart のどれか。
type View struct {
	Latest string `json:"latest"` // いまより新しい版。無ければ空
	State  string `json:"state"`
	Done   int64  `json:"done"`
	Total  int64  `json:"total"`
	Error  string `json:"error"`
}

// Updater は、版の確認と入れ替えを受け持つ。
type Updater struct {
	version string
	source  string
	target  string // 入れ替えるもの。Mac は .app、Windows は .exe
	changed func()
	client  *http.Client
	ready   chan struct{}

	mu   sync.Mutex
	view View
}

// New は、exe として動いているアプリを入れ替える Updater を作る。
func New(version, source, exe string, changed func()) *Updater {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 20 * time.Second
	secure := strings.HasPrefix(source, "https://")
	return &Updater{version: version, source: strings.TrimSuffix(source, "/"), target: targetOf(exe), changed: changed, ready: make(chan struct{}),
		client: &http.Client{Transport: t, CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) > 5 || secure && r.URL.Scheme != "https" {
				return errors.New("転送先が正しくない")
			}
			return nil
		}}}
}

// Ready は、入れ替えが済み、起動し直せるようになると閉じる。
func (u *Updater) Ready() <-chan struct{} { return u.ready }

// Target は、起動し直すアプリの場所を返す。
func (u *Updater) Target() string { return u.target }

func (u *Updater) View() View {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.view
}

func (u *Updater) set(f func(*View)) {
	u.mu.Lock()
	old := u.view
	f(&u.view)
	same := old == u.view
	u.mu.Unlock()
	if !same {
		u.changed()
	}
}

var numbers = regexp.MustCompile(`^(\d{1,6})\.(\d{1,6})\.(\d{1,6})$`)

// newer は、b が a より新しいかを返す。版として読めないときは false を返す。
func newer(a, b string) bool {
	x, y := numbers.FindStringSubmatch(a), numbers.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i < 4; i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return n > m
		}
	}
	return false
}

// Check は、公開されている最新の版を調べる。送るのは普通の閲覧と同じ要求だけで、この PC の情報は含めない。
func (u *Updater) Check(ctx context.Context) error {
	failed := errors.New("更新を確認できませんでした。インターネットに接続しているか確認してください")
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, "GET", u.source+"/releases/latest", nil)
	if err != nil {
		return failed
	}
	// 最新の版のページへ転送されるので、中身は読まずに、転送先の名前から版を知る。
	c := *u.client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	r, err := c.Do(req)
	if err != nil {
		log.Println("更新を確認できません:", err)
		return failed
	}
	r.Body.Close()
	_, v, ok := strings.Cut(r.Header.Get("Location"), "/releases/tag/v")
	if !ok || !numbers.MatchString(v) {
		log.Println("更新を確認できません:", r.Status, r.Header.Get("Location"))
		return failed
	}
	if !newer(u.version, v) {
		v = ""
	}
	u.set(func(s *View) {
		if s.State == "" {
			s.Latest = v
		}
	})
	return nil
}

// Install は、見つけてある新しい版に入れ替える。終わると Ready が閉じる。
func (u *Updater) Install(ctx context.Context) error {
	u.mu.Lock()
	v := u.view.Latest
	if v == "" {
		u.mu.Unlock()
		return errors.New("すでに最新のバージョンです")
	}
	if u.view.State != "" {
		u.mu.Unlock()
		return nil
	}
	u.view.State, u.view.Error, u.view.Done, u.view.Total = "download", "", 0, 0
	u.mu.Unlock()
	u.changed()
	go func() {
		if err := u.install(ctx, v); err != nil {
			u.set(func(s *View) { s.State, s.Error = "", err.Error() })
			return
		}
		u.set(func(s *View) { s.State = "restart" })
		// 画面が「開き直します」に変わるのを待つ。
		time.Sleep(600 * time.Millisecond)
		close(u.ready)
	}()
	return nil
}

func (u *Updater) install(ctx context.Context, v string) error {
	if u.target == "" {
		return errors.New("このアプリの場所には書き込めません。インストールのコマンドで更新してください")
	}
	// 同じ場所に置けば、最後は名前を変えるだけで入れ替えられる。
	work, err := os.MkdirTemp(filepath.Dir(u.target), workPrefix)
	if err != nil {
		log.Println("更新の準備ができません:", err)
		return errors.New("このアプリの場所には書き込めません。インストールのコマンドで更新してください")
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(work)
		}
	}()
	ctx, stop := context.WithTimeout(ctx, 20*time.Minute)
	defer stop()
	failed := errors.New("更新をダウンロードできませんでした。インターネットに接続しているか確認してください")
	from := u.source + "/releases/download/v" + v + "/"
	var sums bytes.Buffer
	if _, err := u.fetch(ctx, from+"SHA256SUMS", &sums, 1<<16, nil); err != nil {
		log.Println("更新をダウンロードできません:", err)
		return failed
	}
	file := filepath.Join(work, asset)
	f, err := os.Create(file)
	if err != nil {
		return failed
	}
	var last time.Time
	sum, err := u.fetch(ctx, from+asset, f, maxSize, func(done, total int64) {
		if time.Since(last) > 300*time.Millisecond {
			last = time.Now()
			u.set(func(s *View) { s.Done, s.Total = done, total })
		}
	})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		log.Println("更新をダウンロードできません:", err)
		return failed
	}
	if want := sumOf(sums.String(), asset); want == "" || want != sum {
		log.Println("更新の中身が一致しません:", want, sum)
		return errors.New("ダウンロードしたファイルが壊れています。もう一度お試しください")
	}
	next, err := unpack(ctx, file, work, v)
	if err != nil {
		log.Println("更新を展開できません:", err)
		return errors.New("ダウンロードしたファイルが壊れています。もう一度お試しください")
	}
	if err := swap(next, u.target, filepath.Join(work, "old")); err != nil {
		log.Println("アプリを入れ替えられません:", err)
		return errors.New("アプリを入れ替えられませんでした。インストールのコマンドで更新してください")
	}
	keep = true // 動いている古いアプリが入っている。次に起動したときに消す
	return nil
}

func (u *Updater) fetch(ctx context.Context, url string, w io.Writer, limit int64, progress func(done, total int64)) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return "", err
	}
	r, err := u.client.Do(req)
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return "", fmt.Errorf("応答 %d", r.StatusCode)
	}
	h := sha256.New()
	buf := make([]byte, 128<<10)
	var done int64
	for {
		n, err := r.Body.Read(buf)
		if done += int64(n); done > limit {
			return "", errors.New("長すぎる")
		}
		h.Write(buf[:n])
		if _, werr := w.Write(buf[:n]); werr != nil {
			return "", werr
		}
		if progress != nil {
			progress(done, r.ContentLength)
		}
		if err == io.EOF {
			return hex.EncodeToString(h.Sum(nil)), nil
		}
		if err != nil {
			return "", err
		}
	}
}

func sumOf(sums, name string) string {
	for l := bufio.NewScanner(strings.NewReader(sums)); l.Scan(); {
		if f := strings.Fields(l.Text()); len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0])
		}
	}
	return ""
}

// swap は、cur を old に退けて next を置く。置けなければ元に戻す。
func swap(next, cur, old string) error {
	if err := os.Rename(cur, old); err != nil {
		return err
	}
	if err := os.Rename(next, cur); err != nil {
		if back := os.Rename(old, cur); back != nil {
			log.Println("元のアプリに戻せません:", back)
		}
		return err
	}
	return nil
}

// Clean は、前の更新で残した古いアプリを消す。古いアプリが終わりきるまでは消せないことがある。
func (u *Updater) Clean() {
	if u.target == "" {
		return
	}
	for range 10 {
		left, _ := filepath.Glob(filepath.Join(filepath.Dir(u.target), workPrefix+"*"))
		ok := true
		for _, p := range left {
			ok = os.RemoveAll(p) == nil && ok
		}
		if ok {
			return
		}
		time.Sleep(time.Second)
	}
}

// unpackExe は、Windows 用の zip から LocalDesk.exe を取り出す。Mac でもテストできるよう、ここに置く。
func unpackExe(file, dir string) (string, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return "", err
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name != "LocalDesk.exe" || f.UncompressedSize64 > maxSize {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return "", err
		}
		defer r.Close()
		p := filepath.Join(dir, "LocalDesk.exe")
		w, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
		if err != nil {
			return "", err
		}
		_, err = io.Copy(w, io.LimitReader(r, maxSize))
		if cerr := w.Close(); err == nil {
			err = cerr
		}
		return p, err
	}
	return "", errors.New("LocalDesk.exe が無い")
}
