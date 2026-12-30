package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func lockDirectory(dir string) (func(), error) {
	p, e := windows.UTF16PtrFromString(filepath.Join(dir, "session.lock"))
	if e != nil {
		return nil, e
	}
	h, e := windows.CreateFile(p, windows.GENERIC_WRITE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if e != nil {
		return nil, e
	}
	return func() { windows.CloseHandle(h) }, nil
}

type watcher []windows.Handle

func newWatch(roots map[string][]string) watcher {
	var w watcher
	for _, paths := range roots {
		for _, p := range paths {
			h, e := windows.FindFirstChangeNotification(p, true, windows.FILE_NOTIFY_CHANGE_FILE_NAME|windows.FILE_NOTIFY_CHANGE_DIR_NAME)
			if e == nil {
				w = append(w, h)
			}
		}
	}
	return w
}
func (w watcher) changed() bool {
	yes := false
	for _, h := range w {
		if status, e := windows.WaitForSingleObject(h, 0); e == nil && status == windows.WAIT_OBJECT_0 {
			_ = windows.FindNextChangeNotification(h)
			yes = true
		}
	}
	return yes
}
func (w watcher) close() {
	for _, h := range w {
		windows.FindCloseChangeNotification(h)
	}
}

func setStartup(enable bool, dir string) error {
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	k, _, e := registry.CreateKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if e != nil {
		return e
	}
	defer k.Close()
	if enable {
		return k.SetStringValue(title, windows.ComposeCommandLine([]string{exe, "--background", "--data-dir", dir}))
	}
	if e = k.DeleteValue(title); e == registry.ErrNotExist {
		return nil
	}
	return e
}
func openFolder(path string) error {
	if info, e := os.Stat(path); e != nil || !info.IsDir() {
		return os.ErrNotExist
	}
	cmd := exec.Command(filepath.Join(os.Getenv("WINDIR"), "explorer.exe"), path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
func openInBrowser(url string) {
	if !strings.HasPrefix(url, "http://127.0.0.1:") {
		return
	}
	_ = windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), windows.StringToUTF16Ptr(url), nil, nil, windows.SW_SHOWNORMAL)
}
