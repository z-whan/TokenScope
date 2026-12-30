package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
	"unsafe"

	webview "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

var (
	user32      = windows.NewLazySystemDLL("user32.dll")
	shell32     = windows.NewLazySystemDLL("shell32.dll")
	pPost       = user32.NewProc("PostMessageW")
	pSend       = user32.NewProc("SendMessageW")
	pDefault    = user32.NewProc("DefWindowProcW")
	pForeground = user32.NewProc("SetForegroundWindow")
	pNotify     = shell32.NewProc("Shell_NotifyIconW")
)

func utf(s string) *uint16    { p, _ := windows.UTF16PtrFromString(s); return p }
func asPtr(p *uint16) uintptr { return uintptr(unsafe.Pointer(p)) }
func showError(s string)      { user32.NewProc("MessageBoxW").Call(0, asPtr(utf(s)), asPtr(utf(title)), 16) }
func winHandle() uintptr {
	var h windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &h)
	return uintptr(h)
}
func loadIcon(size int) uintptr {
	h, _, _ := user32.NewProc("LoadImageW").Call(winHandle(), 1, 1, uintptr(size), uintptr(size), 0x8000)
	if h == 0 {
		h, _, _ = user32.NewProc("LoadIconW").Call(0, 32512)
	}
	return h
}

const (
	trayMsg    = 0x8001
	displayMsg = 0x8002
	updateMsg  = 0x8003
	closeMsg   = 0x10
	hotkeyMsg  = 0x0312
)

type point struct{ X, Y int32 }
type winMSG struct {
	HWND    uintptr
	Message uint32
	W, L    uintptr
	Time    uint32
	Point   point
	Private uint32
}
type wcEx struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Class                        *uint16
	SmallIcon                          uintptr
}
type iconData struct {
	Size               uint32
	Window             uintptr
	ID, Flags, Message uint32
	Icon               uintptr
	Tip                [128]uint16
	State, Mask        uint32
	Info               [256]uint16
	Version            uint32
	Title              [64]uint16
	InfoFlags          uint32
	GUID               windows.GUID
	Balloon            uintptr
}
type tray struct {
	a            *App
	host         panelHost
	wnd, taskbar uintptr
	data         iconData
	lastVersion  uint64
	lastDay      int
	lastTip      string
	added        bool
	hotkey       bool
}

func (t *tray) notify(mode uintptr) {
	r, _, _ := pNotify.Call(mode, uintptr(unsafe.Pointer(&t.data)))
	t.added = mode != 2 && r != 0
}
func (t *tray) refresh() {
	a := t.a
	c := a.cfg.get()
	if t.hotkey != c.Hotkey {
		t.hotkey = c.Hotkey
		if c.Hotkey {
			ok, _, _ := user32.NewProc("RegisterHotKey").Call(t.wnd, 1, 0x4003, 'U')
			a.hotkeyActive.Store(ok != 0)
		} else {
			user32.NewProc("UnregisterHotKey").Call(t.wnd, 1)
			a.hotkeyActive.Store(false)
		}
	}
	version := a.b.version.Load()
	today := time.Now().YearDay()
	if t.lastVersion == version && t.lastDay == today && t.added {
		return
	}
	if t.lastVersion != version || t.lastDay != today {
		q := a.quick()
		t.lastTip = q.total
		if q.split != "" {
			t.lastTip += "\n" + q.split
		}
	}
	t.lastVersion = version
	t.lastDay = today
	state := "已暂停"
	if c.Live {
		state = "实时更新"
	}
	text, _ := windows.UTF16FromString(fmt.Sprintf("%s  ·  %s\n%s", title, state, t.lastTip))
	copy(t.data.Tip[:len(t.data.Tip)-1], text)
	if t.added {
		t.notify(1)
	} else {
		t.notify(0)
	}
}
func (t *tray) menu() {
	m, _, _ := user32.NewProc("CreatePopupMenu").Call()
	if m == 0 {
		return
	}
	defer user32.NewProc("DestroyMenu").Call(m)
	appendItem := func(id, flags uintptr, name string) {
		user32.NewProc("AppendMenuW").Call(m, flags, id, asPtr(utf(name)))
	}
	q := t.a.quick()
	appendItem(0, 1, q.total)
	if q.split != "" {
		appendItem(0, 1, q.split)
	}
	appendItem(0, 0x800, "")
	label := "打开用量面板"
	if t.a.hotkeyActive.Load() {
		label += "\tCtrl+Alt+U"
	}
	appendItem(1, 0, label)
	user32.NewProc("SetMenuDefaultItem").Call(m, 1, 0)
	check := uintptr(0)
	if t.a.cfg.get().Live {
		check = 8
	}
	appendItem(2, check, "实时更新")
	appendItem(3, 0, "立即刷新")
	appendItem(0, 0x800, "")
	appendItem(4, 0, "退出 TokenScope")
	var pt point
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&pt)))
	pForeground.Call(t.wnd)
	id, _, _ := user32.NewProc("TrackPopupMenu").Call(m, 0x0102, uintptr(pt.X), uintptr(pt.Y), 0, t.wnd, 0)
	pPost.Call(t.wnd, 0, 0, 0)
	switch id {
	case 1:
		t.host.show()
	case 2:
		_ = t.a.setLive(!t.a.cfg.get().Live)
		t.lastVersion = 0
		t.refresh()
	case 3:
		t.a.reload()
	case 4:
		t.a.stop()
	}
}
func (t *tray) proc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case trayMsg:
		switch lp {
		case 0x202:
			t.host.show()
		case 0x205, 0x7b:
			t.menu()
		}
	case displayMsg, hotkeyMsg:
		t.host.show()
	case updateMsg:
		t.refresh()
	case t.taskbar:
		t.added = false
		t.refresh()
	case 0x11:
		return 1
	case 0x16:
		if wp != 0 {
			t.a.stop()
		}
	case closeMsg:
		t.a.stop()
		if t.added {
			t.notify(2)
		}
		user32.NewProc("DestroyWindow").Call(hwnd)
	case 2:
		user32.NewProc("PostQuitMessage").Call(0)
	default:
		r, _, _ := pDefault.Call(hwnd, msg, wp, lp)
		return r
	}
	return 0
}

func runShell(a *App) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t := tray{a: a, host: panelHost{a: a}}
	t.taskbar, _, _ = user32.NewProc("RegisterWindowMessageW").Call(asPtr(utf("TaskbarCreated")))
	name := utf("TokenScope.Notification.Window")
	wc := wcEx{Instance: winHandle(), Proc: windows.NewCallback(t.proc), Class: name, Icon: loadIcon(32), SmallIcon: loadIcon(16)}
	wc.Size = uint32(unsafe.Sizeof(wc))
	atom, _, _ := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		showError("无法创建托盘窗口")
		return
	}
	t.wnd, _, _ = user32.NewProc("CreateWindowExW").Call(0x80, asPtr(name), asPtr(utf("TokenScope Tray")), 0, 0, 0, 0, 0, 0, 0, wc.Instance, 0)
	if t.wnd == 0 {
		showError("无法初始化通知区域")
		return
	}
	t.data = iconData{Size: uint32(unsafe.Sizeof(iconData{})), Window: t.wnd, ID: 1, Flags: 7, Message: trayMsg, Icon: wc.SmallIcon}
	t.refresh()
	defer func() {
		t.host.close()
		if t.added {
			t.notify(2)
		}
		user32.NewProc("UnregisterHotKey").Call(t.wnd, 1)
	}()
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		live := a.cfg.get().Live
		for {
			select {
			case <-a.ctx.Done():
				pPost.Call(t.wnd, closeMsg, 0, 0)
				return
			case <-a.open:
				pPost.Call(t.wnd, displayMsg, 0, 0)
			case <-ticker.C:
				v := a.cfg.get().Live
				if live != v {
					a.b.version.Add(1)
					live = v
				}
				pPost.Call(t.wnd, updateMsg, 0, 0)
			}
		}
	}()
	var msg winMSG
	get := user32.NewProc("GetMessageW")
	translate := user32.NewProc("TranslateMessage")
	dispatch := user32.NewProc("DispatchMessageW")
	for {
		ok, _, _ := get.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ok) <= 0 {
			break
		}
		translate.Call(uintptr(unsafe.Pointer(&msg)))
		dispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

var findPanel = windows.NewCallback(func(hwnd uintptr, arg unsafe.Pointer) uintptr {
	f := (*panelFind)(arg)
	var pid uint32
	windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
	if pid == f.pid {
		var class [64]uint16
		user32.NewProc("GetClassNameW").Call(hwnd, uintptr(unsafe.Pointer(&class[0])), 64)
		if windows.UTF16ToString(class[:]) == "webview" {
			f.hwnd = hwnd
			return 0
		}
	}
	return 1
})

type panelFind struct {
	pid  uint32
	hwnd uintptr
}

func panelWindow(pid int) uintptr {
	f := &panelFind{pid: uint32(pid)}
	windows.EnumWindows(findPanel, unsafe.Pointer(f))
	return f.hwnd
}
func activateWindow(pid int) {
	if h := panelWindow(pid); h != 0 {
		if iconic, _, _ := user32.NewProc("IsIconic").Call(h); iconic != 0 {
			user32.NewProc("ShowWindow").Call(h, 9)
		}
		user32.NewProc("BringWindowToTop").Call(h)
		pForeground.Call(h)
	}
}
func closeWindow(pid int) {
	if h := panelWindow(pid); h != 0 {
		pPost.Call(h, closeMsg, 0, 0)
	}
}
func runPanel(dir string, i Instance) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dpi := uintptr(96)
	if p := user32.NewProc("GetDpiForSystem"); p.Find() == nil {
		dpi, _, _ = p.Call()
	}
	sw, _, _ := user32.NewProc("GetSystemMetrics").Call(0)
	sh, _, _ := user32.NewProc("GetSystemMetrics").Call(1)
	w := min(1290*dpi/96, sw*95/100)
	h := min(866*dpi/96, sh*90/100)
	view := webview.NewWithOptions(webview.WebViewOptions{DataPath: filepath.Join(dir, "webview"), AutoFocus: true,
		WindowOptions: webview.WindowOptions{Title: title, Width: uint(w), Height: uint(h), Center: true, IconId: 1}})
	if view == nil {
		os.Exit(2)
	}
	defer view.Destroy()
	view.SetSize(int(min(w, 550*dpi/96)), int(min(h, 460*dpi/96)), webview.HintMin)
	hwnd := uintptr(view.Window())
	pSend.Call(hwnd, 0x80, 0, loadIcon(16))
	pSend.Call(hwnd, 0x80, 1, loadIcon(32))
	view.Navigate(i.ui())
	pForeground.Call(hwnd)
	view.Run()
}
