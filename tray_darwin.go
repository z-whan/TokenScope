package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func coco(name string) bool {
	_, err := purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	return err == nil
}
func cl(n string) objc.ID                         { return objc.ID(objc.GetClass(n)) }
func sel(n string) objc.SEL                       { return objc.RegisterName(n) }
func send(id objc.ID, s string, v ...any) objc.ID { return id.Send(sel(s), v...) }
func ns(s string) objc.ID                         { return send(cl("NSString"), "stringWithUTF8String:", s) }
func nsNew(name string) objc.ID                   { return send(cl(name), "new") }
func showError(s string) {
	cmd := exec.Command("/usr/bin/osascript", "-e", `on run argv
display alert "TokenScope" message (item 1 of argv)
end run`, s)
	_ = cmd.Run()
}
func activateWindow(pid int) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := nsNew("NSAutoreleasePool")
	defer send(pool, "drain")
	app := send(cl("NSRunningApplication"), "runningApplicationWithProcessIdentifier:", int32(pid))
	send(app, "activateWithOptions:", uint64(3))
}
func closeWindow(pid int) { _ = syscall.Kill(pid, syscall.SIGTERM) }

func runShell(a *App) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !coco("AppKit") {
		openInBrowser(a.instance.ui())
		<-a.ctx.Done()
		return
	}
	pool := nsNew("NSAutoreleasePool")
	defer send(pool, "drain")
	app := send(cl("NSApplication"), "sharedApplication")
	send(app, "setActivationPolicy:", int64(1))
	host := panelHost{a: a}
	defer host.close()
	var summary, breakdown, toggle objc.ID
	var lastVersion uint64
	var lastDay int
	update := func() {
		version, day := a.b.version.Load(), time.Now().YearDay()
		if version != lastVersion || day != lastDay {
			lastVersion, lastDay = version, day
			q := a.quick()
			send(summary, "setTitle:", ns(q.total))
			send(breakdown, "setTitle:", ns(q.split))
			send(breakdown, "setHidden:", q.split == "")
		}
		var on int64
		if a.cfg.get().Live {
			on = 1
		}
		send(toggle, "setState:", on)
	}
	action := func(name string, fn func()) objc.MethodDef {
		return objc.MethodDef{Cmd: sel(name + ":"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) { fn() }}
	}
	handler, e := objc.RegisterClass("TokenScopeStatusDelegate", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		action("showPanel", host.show), action("toggleLive", func() { _ = a.setLive(!a.cfg.get().Live); update() }),
		action("reload", a.reload), action("exit", a.stop), action("update", update),
		action("stopLoop", func() {
			host.close()
			send(app, "stop:", objc.ID(0))
			ev := send(cl("NSEvent"), "otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:", uint64(15), struct{ X, Y float64 }{}, uint64(0), float64(0), int64(0), objc.ID(0), int16(0), int64(0), int64(0))
			send(app, "postEvent:atStart:", ev, true)
		}),
		{Cmd: sel("applicationShouldHandleReopen:hasVisibleWindows:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID, _ bool) bool { host.show(); return true }},
	})
	if e != nil {
		openInBrowser(a.instance.ui())
		<-a.ctx.Done()
		return
	}
	delegate := send(objc.ID(handler), "new")
	send(app, "setDelegate:", delegate)
	bar := send(cl("NSStatusBar"), "systemStatusBar")
	item := send(bar, "statusItemWithLength:", float64(-1))
	send(item, "retain")
	button := send(item, "button")
	send(button, "setTitle:", ns("◈ TS"))
	send(button, "setToolTip:", ns(title))
	menu := nsNew("NSMenu")
	add := func(name, action, key string) objc.ID {
		var cmd objc.SEL
		if action != "" {
			cmd = sel(action + ":")
		}
		it := send(menu, "addItemWithTitle:action:keyEquivalent:", ns(name), cmd, ns(key))
		if action != "" {
			send(it, "setTarget:", delegate)
		}
		return it
	}
	summary = add("本机用量", "", "")
	breakdown = add("应用用量", "", "")
	send(menu, "addItem:", send(cl("NSMenuItem"), "separatorItem"))
	add("打开用量面板", "showPanel", "o")
	toggle = add("实时更新", "toggleLive", "")
	add("立即刷新", "reload", "r")
	send(menu, "addItem:", send(cl("NSMenuItem"), "separatorItem"))
	add("退出 TokenScope", "exit", "q")
	send(item, "setMenu:", menu)
	update()
	go func() {
		tick := time.NewTicker(6 * time.Second)
		defer tick.Stop()
		post := func(s string) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			p := nsNew("NSAutoreleasePool")
			defer send(p, "drain")
			send(delegate, "performSelectorOnMainThread:withObject:waitUntilDone:", sel(s+":"), objc.ID(0), false)
		}
		for {
			select {
			case <-a.open:
				post("showPanel")
			case <-tick.C:
				post("update")
			case <-a.ctx.Done():
				post("stopLoop")
				return
			}
		}
	}()
	send(app, "run")
}

type nsRect struct{ X, Y, W, H float64 }

// A programmatic AppKit window has no default Edit menu. Install one so
// WKWebView forwards Command-C/V and text editing to the first responder.
func installPanelMenu(app objc.ID) {
	main := nsNew("NSMenu")
	submenu := func(title string) objc.ID {
		item := send(main, "addItemWithTitle:action:keyEquivalent:", ns(title), objc.SEL(0), ns(""))
		menu := send(send(cl("NSMenu"), "alloc"), "initWithTitle:", ns(title))
		send(item, "setSubmenu:", menu)
		return menu
	}
	item := func(menu objc.ID, title, action, key string) {
		send(menu, "addItemWithTitle:action:keyEquivalent:", ns(title), sel(action+":"), ns(key))
	}
	file := submenu("TokenScope")
	item(file, "隐藏面板", "hide", "h")
	item(file, "关闭面板", "performClose", "w")
	item(file, "退出面板，保留后台", "terminate", "q")
	edit := submenu("编辑")
	item(edit, "撤销", "undo", "z")
	send(edit, "addItem:", send(cl("NSMenuItem"), "separatorItem"))
	item(edit, "剪切", "cut", "x")
	item(edit, "复制", "copy", "c")
	item(edit, "粘贴", "paste", "v")
	item(edit, "全选", "selectAll", "a")
	item(submenu("窗口"), "最小化", "performMiniaturize", "m")
	send(app, "setMainMenu:", main)
}

func runPanel(_ string, i Instance) {
	runtime.LockOSThread()
	if !coco("AppKit") || !coco("WebKit") {
		os.Exit(2)
	}
	pool := nsNew("NSAutoreleasePool")
	defer send(pool, "drain")
	app := send(cl("NSApplication"), "sharedApplication")
	send(app, "setActivationPolicy:", int64(0))
	installPanelMenu(app)
	var win objc.ID
	cls, e := objc.RegisterClass("TokenScopeWindowDelegate", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: sel("windowWillClose:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) { send(app, "terminate:", objc.ID(0)) }},
		{Cmd: sel("applicationDidBecomeActive:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			if win != 0 && objc.Send[bool](win, sel("isMiniaturized")) {
				send(win, "deminiaturize:", objc.ID(0))
			}
		}},
	})
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(2)
	}
	delegate := send(objc.ID(cls), "new")
	screen := objc.Send[nsRect](send(cl("NSScreen"), "mainScreen"), sel("visibleFrame"))
	frame := nsRect{W: min(1290, screen.W*.94), H: min(832, screen.H*.9)}
	if frame.W < 400 || frame.H < 360 {
		frame = nsRect{W: 1100, H: 720}
	}
	win = send(send(cl("NSWindow"), "alloc"), "initWithContentRect:styleMask:backing:defer:", frame, uint64(15), uint64(2), false)
	send(win, "setTitle:", ns(title))
	send(win, "setDelegate:", delegate)
	send(app, "setDelegate:", delegate)
	send(win, "setMinSize:", struct{ W, H float64 }{530, 480})
	config := nsNew("WKWebViewConfiguration")
	web := send(send(cl("WKWebView"), "alloc"), "initWithFrame:configuration:", frame, config)
	if win == 0 || web == 0 {
		os.Exit(2)
	}
	send(win, "setContentView:", web)
	send(web, "setAutoresizingMask:", uint64(18))
	url := send(cl("NSURL"), "URLWithString:", ns(i.ui()))
	send(web, "loadRequest:", send(cl("NSURLRequest"), "requestWithURL:", url))
	send(win, "center")
	send(win, "makeKeyAndOrderFront:", objc.ID(0))
	send(app, "activateIgnoringOtherApps:", true)
	send(app, "run")
}
