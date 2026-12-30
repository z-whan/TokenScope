//go:build !windows

package main

import (
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

func lockDirectory(dir string) (func(), error) {
	f, e := os.OpenFile(filepath.Join(dir, "session.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		f.Close()
		return nil, e
	}
	return func() { f.Close() }, nil
}

type watcher map[string]int64

func newWatch(roots map[string][]string) watcher {
	w := watcher{}
	for _, paths := range roots {
		for _, p := range paths {
			w[p] = 0
		}
	}
	w.changed()
	return w
}
func (w watcher) changed() bool {
	changed := false
	for p, stamp := range w {
		if info, e := os.Stat(p); e == nil && info.ModTime().UnixNano() != stamp {
			w[p] = info.ModTime().UnixNano()
			changed = true
		}
	}
	return changed
}
func (w watcher) close() {}
func openFolder(path string) error {
	command := "open"
	if runtime.GOOS != "darwin" {
		command = "xdg-open"
	}
	cmd := exec.Command(command, path)
	if e := cmd.Start(); e != nil {
		return e
	}
	go cmd.Wait()
	return nil
}
func openInBrowser(url string) {
	if strings.HasPrefix(url, "http://127.0.0.1:") {
		_ = openFolder(url)
	}
}
func setStartup(enabled bool, dir string) error {
	if runtime.GOOS != "darwin" {
		return os.ErrInvalid
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return e
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	target := filepath.Join(home, "Library", "LaunchAgents", "local.tokenscope.desktop.plist")
	if !enabled {
		if e = os.Remove(target); os.IsNotExist(e) {
			return nil
		}
		return e
	}
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	esc := func(s string) string { var b strings.Builder; _ = xml.EscapeText(&b, []byte(s)); return b.String() }
	raw := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>Label</key><string>local.tokenscope.desktop</string>
<key>ProgramArguments</key><array><string>` + esc(exe) + `</string><string>--background</string><string>--data-dir</string><string>` + esc(dir) + `</string></array>
<key>RunAtLoad</key><true/></dict></plist>`
	return writeAtomic(target, []byte(raw))
}
