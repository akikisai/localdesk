package update

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func run(t *testing.T, name string, a ...string) string {
	t.Helper()
	b, err := exec.Command(name, a...).CombinedOutput()
	if err != nil {
		t.Fatal(name, err, string(b))
	}
	return strings.TrimSpace(string(b))
}

// fakeApp は、署名まで済んだ小さなアプリを作り、中の本体の場所を返す。
func fakeApp(t *testing.T, dir, version string) string {
	t.Helper()
	c := filepath.Join(dir, "LocalDesk.app", "Contents")
	os.MkdirAll(filepath.Join(c, "MacOS"), 0o755)
	exe := filepath.Join(c, "MacOS", "localdesk")
	b, err := os.ReadFile("/usr/bin/true")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(exe, b, 0o755)
	os.WriteFile(filepath.Join(c, "Info.plist"), []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>test.localdesk</string><key>CFBundleExecutable</key><string>localdesk</string><key>CFBundleShortVersionString</key><string>`+version+`</string></dict></plist>`), 0o644)
	run(t, "/usr/bin/codesign", "--force", "--sign", "-", filepath.Join(dir, "LocalDesk.app"))
	return exe
}

func zipOf(t *testing.T, app string) []byte {
	t.Helper()
	z := filepath.Join(t.TempDir(), "a.zip")
	run(t, "/usr/bin/ditto", "-c", "-k", "--keepParent", app, z)
	b, _ := os.ReadFile(z)
	return b
}

func versionOf(t *testing.T, dir string) string {
	return run(t, "/usr/bin/plutil", "-extract", "CFBundleShortVersionString", "raw", filepath.Join(dir, "LocalDesk.app", "Contents", "Info.plist"))
}

func TestInstall(t *testing.T) {
	made := t.TempDir()
	fakeApp(t, made, "1.2.0")
	s := newSite(t, "1.2.0", zipOf(t, filepath.Join(made, "LocalDesk.app")))
	d := t.TempDir()
	u := New("1.1.0", s.URL, fakeApp(t, d, "1.1.0"), func() {})
	u.Check(t.Context())
	if err := u.Install(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := u.Install(t.Context()); err != nil {
		t.Error("続けて押すと失敗した", err)
	}
	<-u.Ready()
	if v := u.View(); v.State != "restart" || versionOf(t, d) != "1.2.0" {
		t.Error(v, versionOf(t, d))
	}
	run(t, "/usr/bin/codesign", "--verify", "--deep", filepath.Join(d, "LocalDesk.app"))
	u.Clean()
	if l, _ := os.ReadDir(d); len(l) != 1 {
		t.Error("古いアプリが残った", l)
	}
}

// 署名が壊れたアプリと、名乗る版が違うアプリは入れない。
func TestRefusesBadApp(t *testing.T) {
	for name, spoil := range map[string]func(dir string){
		"署名が壊れている": func(d string) {
			f, _ := os.OpenFile(filepath.Join(d, "LocalDesk.app", "Contents", "Info.plist"), os.O_APPEND|os.O_WRONLY, 0)
			f.WriteString("\n")
			f.Close()
		},
		"版が違う": func(d string) { fakeApp(t, d, "1.0.0") },
	} {
		t.Run(name, func(t *testing.T) {
			made := t.TempDir()
			fakeApp(t, made, "1.2.0")
			spoil(made)
			s := newSite(t, "1.2.0", zipOf(t, filepath.Join(made, "LocalDesk.app")))
			d := t.TempDir()
			u := New("1.1.0", s.URL, fakeApp(t, d, "1.1.0"), func() {})
			u.Check(t.Context())
			u.Install(t.Context())
			if v := wait(t, u); v.Error == "" || versionOf(t, d) != "1.1.0" {
				t.Error(v, versionOf(t, d))
			}
		})
	}
}

func TestTarget(t *testing.T) {
	for exe, want := range map[string]string{
		"/Applications/LocalDesk.app/Contents/MacOS/localdesk":                               "/Applications/LocalDesk.app",
		"/private/var/folders/a/AppTranslocation/B/d/LocalDesk.app/Contents/MacOS/localdesk": "",
		"/tmp/x/localdesk": "",
	} {
		if got := targetOf(exe); got != want {
			t.Errorf("%s: %q", exe, got)
		}
	}
}

// 書き込めない場所にあるときは、別の方法を案内する。
func TestReadOnlyPlace(t *testing.T) {
	s := newSite(t, "1.2.0", nil)
	d := t.TempDir()
	u := New("1.1.0", s.URL, fakeApp(t, d, "1.1.0"), func() {})
	os.Chmod(d, 0o555)
	defer os.Chmod(d, 0o755)
	u.Check(t.Context())
	u.Install(t.Context())
	if v := wait(t, u); !strings.Contains(v.Error, "コマンド") {
		t.Error(v)
	}
}

// 壊れたものや途中で切れたものでは、いまのアプリを変えず、作りかけも残さない。
func TestBrokenDownloadKeepsApp(t *testing.T) {
	for name, spoil := range map[string]func(*site){
		"中身が違う":     func(s *site) { s.zip = []byte("別の中身") },
		"一覧に無い":     func(s *site) { s.sums = "00  other.zip\n" },
		"展開できない":    func(*site) {},
		"一覧を受け取れない": func(s *site) { s.sums = strings.Repeat("x", 1<<17) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, "1.2.0", []byte("zip ではない"))
			spoil(s)
			d := t.TempDir()
			exe := fakeApp(t, d, "1.1.0")
			u := New("1.1.0", s.URL, exe, func() {})
			u.Check(t.Context())
			if err := u.Install(context.Background()); err != nil {
				t.Fatal(err)
			}
			if v := wait(t, u); v.Error == "" || v.State != "" || v.Latest != "1.2.0" {
				t.Error(v)
			}
			if _, err := os.Stat(exe); err != nil {
				t.Error("アプリが無くなった", err)
			}
			if l, _ := os.ReadDir(d); len(l) != 1 {
				t.Error("作りかけが残った", l)
			}
		})
	}
}

func wait(t *testing.T, u *Updater) View {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if v := u.View(); v.State != "download" {
			return v
		}
	}
	t.Fatal("終わらない")
	return View{}
}
