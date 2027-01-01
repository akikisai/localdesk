// localdesk は、LocalDesk の本体を起動する。
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"localdesk/internal/platform"
	"localdesk/internal/server"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	base, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	home := env("LOCALDESK_HOME", filepath.Join(base, "LocalDesk"))
	if err := os.MkdirAll(home, 0o700); err != nil {
		log.Fatal(err)
	}
	if f, err := os.OpenFile(filepath.Join(home, "localdesk.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
		log.SetOutput(f)
	}
	opt := server.Options{
		Home:       home,
		Bind:       env("LOCALDESK_BIND", ""),
		HTTPSPorts: strings.Split(env("LOCALDESK_HTTPS", "443,8443,47843"), ","),
		HTTPPorts:  strings.Split(env("LOCALDESK_HTTP", "80,8080,47880"), ","),
		LocalPort:  env("LOCALDESK_LOCAL", "47810"),
		Quiet:      os.Getenv("LOCALDESK_QUIET") != "",
		Tick:       2 * time.Second,
	}
	// 2 つ目を起動しても、同じ共有フォルダを二重に動かさず、すでに動いている方の窓を開く。
	running := filepath.Join(home, "running")
	if b, err := os.ReadFile(running); err == nil {
		u := strings.TrimSpace(string(b))
		c := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		if r, err := c.Get(u); err == nil {
			r.Body.Close()
			if r.StatusCode == http.StatusSeeOther {
				fmt.Println("URL " + u)
				platform.OpenWindow(u)
				return
			}
		}
	}
	n, err := server.New(opt)
	if err != nil {
		log.Fatal(err)
	}
	if err := n.Start(); err != nil {
		log.Fatal(err)
	}
	u := n.URL()
	os.WriteFile(running, []byte(u), 0o600)
	stop := func() {
		os.Remove(running)
		n.Stop()
	}
	fmt.Println("URL " + u)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	if runtime.GOOS == "windows" {
		go func() {
			if platform.OpenWindow(u) {
				sig <- os.Interrupt
			}
		}()
	}
	if os.Getenv("LOCALDESK_PARENT") != "" {
		// Mac のアプリが強制終了されたときに、サーバーだけが残らないようにする。
		go func() {
			for p := os.Getppid(); os.Getppid() == p; time.Sleep(time.Second) {
			}
			sig <- os.Interrupt
		}()
	}
	<-sig
	stop()
}
