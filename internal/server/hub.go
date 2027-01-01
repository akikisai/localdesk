package server

import (
	"maps"
	"slices"
	"sync"
)

// hub は、開いている画面に「変わった」とだけ知らせる。中身は画面が取り直す。
type hub struct {
	mu   sync.Mutex
	subs map[chan struct{}]string
}

func newHub() *hub { return &hub{subs: map[chan struct{}]string{}} }

func (h *hub) notify() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (h *hub) join(id string) chan struct{} {
	c := make(chan struct{}, 1)
	h.mu.Lock()
	h.subs[c] = id
	h.mu.Unlock()
	h.notify()
	return c
}

func (h *hub) leave(c chan struct{}) {
	h.mu.Lock()
	delete(h.subs, c)
	h.mu.Unlock()
	h.notify()
}

func (h *hub) online() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	set := map[string]bool{}
	for _, id := range h.subs {
		if id != "" {
			set[id] = true
		}
	}
	return slices.Sorted(maps.Keys(set))
}
