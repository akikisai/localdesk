package update

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const asset = "LocalDesk-mac.zip"

// targetOf は、本体を含む .app を返す。アプリとして動いていなければ空を返す。
func targetOf(exe string) string {
	app := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	// zip を展開してそのまま開いたアプリは、macOS が読み取り専用の写しから動かす。
	if filepath.Ext(app) != ".app" || strings.Contains(app, "/AppTranslocation/") {
		return ""
	}
	return app
}

// unpack は、展開したアプリの署名と版を確かめて、その場所を返す。
func unpack(ctx context.Context, zip, dir, version string) (string, error) {
	out := filepath.Join(dir, "new")
	if err := exec.CommandContext(ctx, "/usr/bin/ditto", "-x", "-k", zip, out).Run(); err != nil {
		return "", err
	}
	app := filepath.Join(out, "LocalDesk.app")
	if err := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", app).Run(); err != nil {
		return "", err
	}
	v, err := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", "CFBundleShortVersionString", "raw", filepath.Join(app, "Contents", "Info.plist")).Output()
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(v)) != version {
		return "", errors.New("版が違う")
	}
	_, err = os.Stat(filepath.Join(app, "Contents", "MacOS", "localdesk"))
	return app, err
}
