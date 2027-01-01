package server

import (
	"context"
	"net/http"
	"time"

	"localdesk/internal/update"
)

// 新しい版が出ても急いで入れる必要は無いので、確認は半日に 1 回にする。
const updateEvery = 12 * time.Hour

func (n *Node) updateLoop() {
	n.up.Clean()
	if n.opt.Version == "" {
		return
	}
	var last time.Time
	wait := n.opt.Tick
	for {
		select {
		case <-n.quit:
			return
		case <-time.After(wait):
		}
		// スリープの間は時計だけが進むので、短い間隔で見て、前回からの時間で決める。
		wait = 10 * time.Minute
		n.mu.Lock()
		on := !n.cfg.ManualUpdate
		n.mu.Unlock()
		if on && time.Since(last.Round(0)) > updateEvery && n.up.Check(n.ctx) == nil {
			last = time.Now()
		}
	}
}

// Updated は、入れ替えが済み、起動し直せるようになると閉じる。
func (n *Node) Updated() <-chan struct{} { return n.up.Ready() }

// App は、起動し直すアプリの場所を返す。
func (n *Node) App() string { return n.up.Target() }

func (n *Node) updateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/update/check", func(w http.ResponseWriter, r *http.Request) {
		if err := n.up.Check(r.Context()); err != nil {
			reply(w, err)
			return
		}
		writeJSON(w, n.up.View())
	})
	mux.HandleFunc("POST /api/update/install", func(w http.ResponseWriter, r *http.Request) { reply(w, n.up.Install(n.ctx)) })
	mux.HandleFunc("POST /api/update/auto", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ On bool }
		if !decode(w, r, &in) {
			return
		}
		n.mu.Lock()
		n.cfg.ManualUpdate = !in.On
		err := n.save()
		n.mu.Unlock()
		n.changed()
		reply(w, err)
	})
}

func newUpdater(opt Options, changed func()) *update.Updater {
	src := opt.UpdateFrom
	if src == "" {
		src = update.Source
	}
	return update.New(opt.Version, src, opt.Exe, changed)
}

func quitContext(quit <-chan struct{}) context.Context {
	ctx, stop := context.WithCancel(context.Background())
	go func() { <-quit; stop() }()
	return ctx
}
