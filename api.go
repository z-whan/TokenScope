package main

import (
	"bytes"
	"embed"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

//go:embed ui/*
var assets embed.FS

func respond(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}
func failure(w http.ResponseWriter, code int, s string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": s})
}
func parseBody(r *http.Request, v any) bool {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && d.Decode(&struct{}{}) == io.EOF
}
func (a *App) routes() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self' 'unsafe-inline'; script-src 'self'; img-src 'self' data:; connect-src 'self'; font-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		if r.Host != a.instance.Address || r.Header.Get("Sec-Fetch-Site") == "cross-site" || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != a.instance.base()) {
			failure(w, 403, "仅允许本机面板访问")
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.NotFound(w, r)
				return
			}
			name := strings.TrimPrefix(r.URL.Path, "/")
			if name == "" {
				name = "index.html"
			}
			data, e := assets.ReadFile("ui/" + name)
			if e != nil {
				http.NotFound(w, r)
				return
			}
			kind := mime.TypeByExtension(path.Ext(name))
			if strings.HasSuffix(name, ".js") {
				kind = "text/javascript; charset=utf-8"
			}
			w.Header().Set("Content-Type", kind)
			w.Write(data)
			return
		}
		if !secretMatch(a.instance.Secret, r.Header.Get("X-TokenScope")) {
			failure(w, 401, "面板已失效，请从托盘重新打开")
			return
		}
		if r.Method == http.MethodGet {
			a.get(w, r)
			return
		}
		if r.Method != http.MethodPost || strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
			failure(w, 405, "请求方式无效")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
		a.post(w, r)
	})
}
func (a *App) get(w http.ResponseWriter, r *http.Request) {
	c := a.cfg.get()
	switch r.URL.Path {
	case "/api/diagnostics":
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		a.b.mu.RLock()
		n := len(a.b.local)
		a.b.mu.RUnlock()
		respond(w, map[string]any{"records": n, "heap": m.HeapAlloc, "heapHeld": m.HeapSys - m.HeapReleased, "inuse": m.HeapInuse, "sys": m.Sys, "gc": m.NumGC, "goroutines": runtime.NumGoroutine()})
	case "/api/status":
		respond(w, map[string]any{
			"allowances": a.b.quotaSnapshot(),
			"claudeHook": a.hookState(), "claudeNote": a.claudeNote.Load(),
			"version": a.b.version.Load(), "now": time.Now().UnixMilli(), "os": runtime.GOOS,
			"settings": c.Settings, "scan": a.scanner.stats(), "net": a.mesh.status(), "quotas": a.b.quotas(),
			"hotkeyActive": a.hotkeyActive.Load(), "message": a.shellMessage.Load(), "rebuilding": a.rebuilding.Load(),
			"dataDir": a.dir, "labels": c.labels(), "priceDate": priceDate,
		})
	case "/api/report":
		q := r.URL.Query()
		res, err := a.b.report(parseFilter(q), positiveNumber(q.Get("page"), 1), min(100, positiveNumber(q.Get("size"), 25)), c.labels(), withOverrides(c.Rates), time.Now())
		if err != nil {
			failure(w, 400, err.Error())
			return
		}
		respond(w, res)
	case "/api/prices":
		p := withOverrides(c.Rates)
		models := map[string]Rate{}
		inspect := func(rows []Event) {
			for _, e := range rows {
				if _, ok := models[e.Model]; !ok {
					models[e.Model], _ = p.lookup(e.Model)
				}
			}
		}
		a.b.mu.RLock()
		inspect(a.b.local)
		for _, list := range a.b.remote {
			inspect(list)
		}
		a.b.mu.RUnlock()
		respond(w, map[string]any{"date": priceDate, "rates": p.list(), "models": models})
	default:
		http.NotFound(w, r)
	}
}
func (a *App) post(w http.ResponseWriter, r *http.Request) {
	var err error
	var answer any = map[string]bool{"ok": true}
	switch r.URL.Path {
	case "/api/open":
		a.show()
	case "/api/claude-hook":
		var data struct {
			Enable *bool `json:"enable"`
		}
		if !parseBody(r, &data) || data.Enable == nil {
			failure(w, 400, "需要明确开关状态")
			return
		}
		err = a.setHook(*data.Enable)
	case "/api/refresh":
		a.reload()
	case "/api/live":
		var data struct {
			Live *bool `json:"live"`
		}
		if !parseBody(r, &data) || data.Live == nil {
			failure(w, 400, "缺少开关状态")
			return
		}
		err = a.setLive(*data.Live)
	case "/api/preferences":
		var data Settings
		if !parseBody(r, &data) {
			failure(w, 400, "设置格式无效")
			return
		}
		err = a.preferences(data)
	case "/api/invite":
		answer, err = a.mesh.invite()
	case "/api/revoke":
		a.mesh.revoke()
	case "/api/pair":
		var data struct {
			Code string `json:"code"`
		}
		if !parseBody(r, &data) {
			failure(w, 400, "配对码无效")
			return
		}
		err = a.mesh.join(data.Code)
	case "/api/forget":
		var data struct {
			ID string `json:"id"`
		}
		if !parseBody(r, &data) {
			failure(w, 400, "设备无效")
			return
		}
		err = a.mesh.forget(data.ID)
	case "/api/prices":
		var req struct {
			Rate  Rate `json:"rate"`
			Reset bool `json:"reset"`
		}
		if !parseBody(r, &req) || !req.Rate.allowed() {
			failure(w, 400, "请填入有效的模型和非负单价")
			return
		}
		k := strings.ToLower(req.Rate.Model)
		err = a.cfg.update(func(c *Config) {
			if req.Reset {
				delete(c.Rates, k)
			} else {
				c.Rates[k] = req.Rate
			}
		})
		a.b.version.Add(1)
	case "/api/export":
		c := a.cfg.get()
		var f string
		f, err = a.export(parseFilter(r.URL.Query()), c)
		answer = map[string]string{"path": f}
	case "/api/folder":
		var req struct {
			Folder string `json:"folder"`
		}
		if !parseBody(r, &req) || (req.Folder != "imports" && req.Folder != "exports" && req.Folder != "") {
			failure(w, 400, "目录无效")
			return
		}
		if a.headless {
			err = errors.New("无窗口模式不支持打开文件夹")
		} else {
			err = openFolder(filepath.Join(a.dir, req.Folder))
		}
	case "/api/rebuild":
		var req struct {
			Confirm bool `json:"confirm"`
		}
		if !parseBody(r, &req) || !req.Confirm {
			failure(w, 400, "需要确认重建索引")
			return
		}
		if a.scanner.stats().Busy || !a.rebuilding.CompareAndSwap(false, true) {
			err = errors.New("当前扫描尚未完成")
		} else {
			a.reload()
		}
	case "/api/exit":
		time.AfterFunc(120*time.Millisecond, a.stop)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		var pe *os.PathError
		if errors.As(err, &pe) {
			failure(w, 500, "文件操作失败，请检查本机权限和可用空间")
			return
		}
		failure(w, 400, err.Error())
		return
	}
	respond(w, answer)
}

func (a *App) preferences(v Settings) error {
	a.prefsMu.Lock()
	defer a.prefsMu.Unlock()
	v.Name = cleanLabel(v.Name, 80)
	if v.Name == "" || v.Seconds < 1 || v.Seconds > 60 {
		return errors.New("设备名不能为空，刷新间隔为 1 至 60 秒")
	}
	before := a.cfg.get().Settings
	if v.Startup != before.Startup {
		if a.headless {
			return errors.New("无窗口模式无法修改登录启动")
		}
		if err := setStartup(v.Startup, a.dir); err != nil {
			return errors.New("无法修改登录启动设置")
		}
	}
	if v.Network && !before.Network {
		if e := a.mesh.enable(); e != nil {
			if v.Startup != before.Startup {
				_ = setStartup(before.Startup, a.dir)
			}
			return e
		}
	}
	if e := a.cfg.update(func(c *Config) { c.Settings = v }); e != nil {
		if v.Startup != before.Startup {
			_ = setStartup(before.Startup, a.dir)
		}
		if !before.Network {
			a.mesh.disable()
		}
		return e
	}
	if !v.Network && before.Network {
		a.mesh.disable()
	}
	if v.Network && before.Network && !a.mesh.status().Active {
		// Offline devices must still be able to change their local settings.
		a.mesh.wake()
	}
	if before.Name != v.Name {
		a.b.version.Add(1)
	}
	trigger(a.changed)
	if v.Live && !before.Live || v.Network && !before.Network {
		a.reload()
	}
	return nil
}

func csvText(s string) string {
	if s != "" && strings.ContainsAny(s[:1], "=+-@\r\n\t") {
		return "'" + s
	}
	return s
}
func (a *App) export(q Filter, c Config) (string, error) {
	devs := c.labels()
	prices := withOverrides(c.Rates)
	now := time.Now()
	res, err := a.b.report(q, 1, 1_000_000, devs, prices, now)
	if err != nil {
		return "", err
	}
	if res.Pages > 1 {
		return "", errors.New("记录超过 100 万条，请缩小时间范围")
	}
	if len(res.Details) == 0 {
		return "", errors.New("当前筛选没有可导出的记录")
	}
	dir := filepath.Join(a.dir, "exports")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	var buf bytes.Buffer
	buf.WriteString("\xef\xbb\xbf")
	out := csv.NewWriter(&buf)
	out.UseCRLF = true
	_ = out.Write([]string{"本地时间", "设备", "应用", "模型", "会话类型", "项目", "匿名会话", "普通输入", "缓存读取", "短时写入", "长时写入", "普通输出", "推理", "其他", "总 Token", "估价覆盖 Token", "API 估算 USD"})
	n := func(v int64) string { return strconv.FormatInt(v, 10) }
	for _, d := range res.Details {
		dollar := ""
		if d.Priced > 0 {
			dollar = fmt.Sprintf("%.8f", d.USD)
		}
		if err = out.Write([]string{time.UnixMilli(d.At).Format(time.RFC3339Nano), csvText(devs[d.Device]), d.App, csvText(d.Model), d.Kind, csvText(d.Project), d.Session, n(d.In), n(d.Read), n(d.Write), n(d.Long), n(d.Out), n(d.Think), n(d.Extra), n(d.Total), n(d.Priced), dollar}); err != nil {
			return "", err
		}
	}
	out.Flush()
	if err = out.Error(); err != nil {
		return "", err
	}
	name := filepath.Join(dir, "TokenScope-"+now.Format("20060102-150405.000")+".csv")
	return name, writeAtomic(name, buf.Bytes())
}
