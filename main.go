package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

const title = "TokenScope"

type Instance struct {
	Address string `json:"address"`
	Secret  string `json:"secret"`
	PID     int    `json:"pid"`
}

func (i Instance) base() string { return "http://" + i.Address }
func (i Instance) ui() string   { return i.base() + "/#" + i.Secret }
func loadInstance(dir string) (Instance, error) {
	var i Instance
	raw, e := os.ReadFile(filepath.Join(dir, "instance.json"))
	if e != nil {
		return i, e
	}
	if json.Unmarshal(raw, &i) != nil || !safeTag.MatchString(i.Secret) {
		return i, errors.New("实例信息无效")
	}
	host, port, e := net.SplitHostPort(i.Address)
	n, err := strconv.Atoi(port)
	if e != nil || err != nil || host != "127.0.0.1" || n < 1024 || n > 65535 {
		return i, errors.New("本地地址无效")
	}
	return i, nil
}
func (i Instance) notify() bool {
	client := &http.Client{Timeout: 1200 * time.Millisecond, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequest(http.MethodPost, i.base()+"/api/open", bytes.NewBufferString("{}"))
	req.Header.Set("X-TokenScope", i.Secret)
	req.Header.Set("Content-Type", "application/json")
	r, e := client.Do(req)
	if e != nil {
		return false
	}
	r.Body.Close()
	return r.StatusCode == 200
}

type App struct {
	quotaRefresh chan struct{}
	ctx          context.Context
	stop         context.CancelFunc
	cfg          *ConfigFile
	b            *Book
	scanner      *Scanner
	mesh         *Mesh
	instance     Instance
	dir          string
	headless     bool
	refresh      chan struct{}
	changed      chan struct{}
	open         chan struct{}
	done         chan struct{}
	prefsMu      sync.Mutex
	hotkeyActive atomic.Bool
	claudeNote   atomic.Value
	shellMessage atomic.Value
	closing      atomic.Bool
	rebuilding   atomic.Bool
}

func defaultDataDir() string {
	if runtime.GOOS == "windows" && os.Getenv("LOCALAPPDATA") != "" {
		return filepath.Join(os.Getenv("LOCALAPPDATA"), title)
	}
	d, _ := os.UserConfigDir()
	return filepath.Join(d, title)
}
func trigger(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
func (a *App) show()           { trigger(a.open) }
func (a *App) reload()         { trigger(a.refresh); trigger(a.quotaRefresh); a.mesh.wake() }
func (a *App) notice(s string) { a.shellMessage.Store(s) }
func (a *App) setLive(v bool) error {
	a.prefsMu.Lock()
	defer a.prefsMu.Unlock()
	if err := a.cfg.update(func(c *Config) { c.Live = v }); err != nil {
		return err
	}
	trigger(a.changed)
	if v {
		a.reload()
	}
	return nil
}
func (a *App) runScans() {
	defer close(a.done)
	watch := newWatch(a.scanner.roots())
	defer watch.close()
	timer := time.NewTimer(0)
	defer timer.Stop()
	initial := true
	for {
		force := false
		select {
		case <-a.ctx.Done():
			return
		case <-a.refresh:
			force = true
		case <-a.changed:
		case <-timer.C:
		}
		c := a.cfg.get()
		if initial || force || c.Live {
			force = force || initial || watch.changed()
			if a.rebuilding.Load() {
				if e := a.rebuild(); e != nil {
					a.notice("重建失败，已保留原索引")
				} else {
					a.notice("索引已重建")
				}
				a.rebuilding.Store(false)
			} else {
				info, err := a.scanner.scan(a.ctx, force)
				if a.ctx.Err() != nil {
					return
				}
				if err != nil {
					a.notice("无法更新索引，请检查数据目录")
				}
				if initial || info.Read > 32<<20 {
					debug.FreeOSMemory()
				}
			}
			initial = false
		}
		d := time.Duration(c.Seconds) * time.Second
		if !c.Live {
			d = time.Hour
		}
		timer.Reset(d)
	}
}

// Rebuild in a separate directory. A failed read cannot replace a valid index.
func (a *App) rebuild() error {
	tmp, err := os.MkdirTemp(a.dir, "rebuild-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	b := emptyBook(tmp)
	s := newScanner(a.scanner.home, a.dir, a.scanner.customHome, b)
	info, err := s.scan(a.ctx, true)
	if err != nil {
		return err
	}
	for _, st := range info.Sources {
		if st.ReadErrors > 0 {
			return errors.New("存在未能读取的文件")
		}
	}
	if err = b.compact(true); err != nil {
		return err
	}
	if err = os.Rename(filepath.Join(tmp, indexName), filepath.Join(a.dir, indexName)); err != nil {
		return err
	}
	a.b.mu.Lock()
	a.b.files = b.files
	a.b.byID = b.byID
	a.b.local = b.local
	a.b.labels = b.labels
	a.b.frames = b.frames
	a.b.writes = b.writes
	a.b.replacements++
	a.b.version.Add(1)
	a.b.mu.Unlock()
	a.scanner.watched = s.watched
	a.scanner.lastFull = s.lastFull
	a.scanner.lastDBCheck = s.lastDBCheck
	a.scanner.ocPathsCached = s.ocPathsCached
	a.scanner.ocBytes = s.ocBytes
	a.scanner.publish(info)
	debug.FreeOSMemory()
	return nil
}

func main() {
	runtime.LockOSThread()
	runtime.GOMAXPROCS(min(4, runtime.GOMAXPROCS(0)))
	debug.SetMemoryLimit(58 << 20)
	debug.SetGCPercent(65)
	data := flag.String("data-dir", defaultDataDir(), "数据与索引目录")
	home := flag.String("home", "", "指定要统计的用户目录")
	port := flag.Int("port", uiPort, "仅本机的面板端口，0 为自动分配")
	hidden := flag.Bool("background", false, "仅启动托盘")
	headless := flag.Bool("headless", false, "仅运行本地服务（无托盘）")
	panel := flag.Bool("panel", false, "内部窗口进程")
	statusLine := flag.Bool("claude-status", false, "接收 Claude Code 状态栏额度")
	once := flag.Bool("once", false, "同步扫描一次并输出用量摘要")
	flag.Parse()
	dir, err := filepath.Abs(*data)
	if err != nil {
		return
	}
	if *statusLine {
		claudeStatus(dir)
		return
	}
	if *panel {
		if i, e := loadInstance(dir); e == nil {
			runPanel(dir, i)
		}
		return
	}
	if err = launch(dir, *home, *port, *hidden, *headless, *once); err != nil {
		if !*headless && !*once && !*hidden {
			showError(err.Error())
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func launch(dir, home string, port int, hidden, headless, once bool) error {
	if err := os.MkdirAll(filepath.Join(dir, "imports"), 0700); err != nil {
		return err
	}
	lock, e := lockDirectory(dir)
	if e != nil {
		for range 8 {
			if prev, err := loadInstance(dir); err == nil && prev.notify() {
				return nil
			}
			time.Sleep(150 * time.Millisecond)
		}
		return errors.New("数据目录正在使用或不可写")
	}
	defer lock()
	custom := home != ""
	if !custom {
		home, e = os.UserHomeDir()
	} else {
		home, e = filepath.Abs(home)
	}
	if e != nil {
		return e
	}
	cfg, e := newConfig(dir)
	if e != nil {
		return e
	}
	b := emptyBook(dir)
	if e = b.restore(); e != nil {
		return e
	}
	scanner := newScanner(home, dir, custom, b)
	base, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if once {
		info, e := scanner.scan(base, true)
		if e != nil {
			return e
		}
		rep, e := b.report(Filter{Range: "all"}, 1, 1, cfg.get().labels(), withOverrides(cfg.get().Rates), time.Now())
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"scan": info, "all": rep.All, "today": rep.Today, "apps": rep.Apps, "models": rep.Models})
	}
	ls, e := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
	if e != nil && port == uiPort {
		ls, e = net.Listen("tcp4", "127.0.0.1:0")
	}
	if e != nil {
		return e
	}
	defer ls.Close()
	ctx, stop := context.WithCancel(base)
	defer stop()
	a := &App{ctx: ctx, stop: stop, cfg: cfg, b: b, scanner: scanner, mesh: newMesh(cfg, b),
		instance: Instance{ls.Addr().String(), secret(24), os.Getpid()}, dir: dir, headless: headless,
		refresh: make(chan struct{}, 1), changed: make(chan struct{}, 1), open: make(chan struct{}, 1), done: make(chan struct{})}
	a.notice("")
	a.quotaRefresh = make(chan struct{}, 1)
	raw, _ := json.Marshal(a.instance)
	path := filepath.Join(dir, "instance.json")
	if e = writeAtomic(path, raw); e != nil {
		return e
	}
	defer os.Remove(path)
	srv := &http.Server{Handler: a.routes(), ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 25 * time.Second, MaxHeaderBytes: 16 << 10}
	go func() {
		if e := srv.Serve(ls); e != nil && !errors.Is(e, http.ErrServerClosed) {
			stop()
		}
	}()
	go a.runScans()
	go a.collectQuotas()
	go a.mesh.loop(ctx)
	if headless {
		<-ctx.Done()
	} else {
		if !hidden {
			a.show()
		}
		runShell(a)
		stop()
	}
	a.closing.Store(true)
	a.mesh.disable()
	timeout, finish := context.WithTimeout(context.Background(), 2*time.Second)
	defer finish()
	_ = srv.Shutdown(timeout)
	<-a.done
	return nil
}
