package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"
)

func humanCount(n int64) string {
	switch {
	case n >= 100_000_000:
		return fmt.Sprintf("%.2f 亿", float64(n)/1e8)
	case n >= 10_000:
		return fmt.Sprintf("%.1f 万", float64(n)/1e4)
	default:
		return fmt.Sprint(n)
	}
}

// A tray readout should not allocate a full report or require a webview.
type quickUsage struct {
	total, split string
}

func (a *App) quick() quickUsage {
	now := time.Now()
	start, end := dateFloor(now).UnixMilli(), now.UnixMilli()
	var total int64
	apps := make(map[string]int64)
	a.b.mu.RLock()
	var seen map[uint64]bool
	title := "本机今日 "
	if len(a.b.remote) != 0 {
		seen = make(map[uint64]bool)
		title = "汇总今日 "
	}
	add := func(rows []Event) {
		for i := range rows {
			v := &rows[i]
			if v.At < start || v.At > end || (seen != nil && seen[v.ID]) {
				continue
			}
			if seen != nil {
				seen[v.ID] = true
			}
			total += v.Sum()
			apps[v.Source] += v.Sum()
		}
	}
	add(a.b.local)
	for _, rows := range a.b.remote {
		add(rows)
	}
	a.b.mu.RUnlock()
	names := make([]string, 0, len(apps))
	for name := range apps {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if apps[names[i]] == apps[names[j]] {
			return names[i] < names[j]
		}
		return apps[names[i]] > apps[names[j]]
	})
	var split []string
	for _, n := range names[:min(3, len(names))] {
		split = append(split, n+" "+humanCount(apps[n]))
	}
	if len(names) > 3 {
		split = append(split, "…")
	}
	return quickUsage{title + humanCount(total) + " tokens", strings.Join(split, " · ")}
}

type panelHost struct {
	a     *App
	mu    sync.Mutex
	child *exec.Cmd
}

func (h *panelHost) show() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.child != nil {
		activateWindow(h.child.Process.Pid)
		return
	}
	exe, e := os.Executable()
	if e != nil {
		return
	}
	p := exec.Command(exe, "--panel", "--data-dir", h.a.dir)
	if p.Start() != nil {
		openInBrowser(h.a.instance.ui())
		return
	}
	h.child = p
	go func() {
		e := p.Wait()
		// Drop transient chart/JSON buffers when the webview is gone.
		debug.FreeOSMemory()
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.child == p {
			h.child = nil
		}
		if e != nil && h.a.ctx.Err() == nil {
			openInBrowser(h.a.instance.ui())
		}
	}()
}
func (h *panelHost) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.child != nil {
		closeWindow(h.child.Process.Pid)
	}
}
