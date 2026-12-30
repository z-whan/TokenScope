package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/tidwall/gjson"
)

// Only these whitelisted values can enter the quota cache and peer protocol.
type Quota struct {
	Source  string  `json:"source"`
	Label   string  `json:"label"`
	Via     string  `json:"via"`
	Used    float64 `json:"used"`
	At      int64   `json:"at"`
	Reset   int64   `json:"reset"`
	Minutes int64   `json:"minutes"`
	Credits bool    `json:"credits,omitempty"`
}

func (q Quota) valid() bool {
	return (q.Source == Claude || q.Source == Codex || q.Source == Antigravity) && q.Label != "" && q.Label == cleanLabel(q.Label, 160) && q.Via == cleanLabel(q.Via, 40) && q.Used >= 0 && q.Used <= 1e12 && q.At > 1420070400000 && q.At < 4102444800000 && q.Reset >= 0 && q.Reset < 4102444800000 && q.Minutes >= 0 && q.Minutes < 525601
}
func windowName(m int64) string {
	if m%1440 == 0 {
		return fmt.Sprintf("%d 天", m/1440)
	}
	if m%60 == 0 {
		return fmt.Sprintf("%d 小时", m/60)
	}
	return fmt.Sprintf("%d 分钟", m)
}
func quotaFile(p string, n int64) []byte {
	f, e := os.Open(p)
	if e != nil {
		return nil
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, n+1))
	if e != nil || int64(len(b)) > n {
		return nil
	}
	return b
}
func statusLimits(raw []byte, at int64) []Quota {
	var rows []Quota
	for _, field := range []struct {
		key  string
		mins int64
	}{{"five_hour", 300}, {"seven_day", 10080}, {"spend_limit", 0}} {
		obj := gjson.GetBytes(raw, "rate_limits."+field.key)
		used := obj.Get("used_percentage")
		if used.Type != gjson.Number {
			continue
		}
		label := windowName(field.mins)
		if field.mins == 0 {
			label = "网关支出上限"
		}
		reset := unixMillis(obj.Get("resets_at").String())
		q := Quota{Claude, label, "Claude Code", used.Float(), at, reset, field.mins, false}
		if q.valid() {
			rows = append(rows, q)
		}
	}
	return rows
}
func claudeStatus(dir string) {
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 2<<20))
	if err != nil || !gjson.ValidBytes(raw) {
		return
	}
	rows := statusLimits(raw, time.Now().UnixMilli())
	if len(rows) == 0 {
		return
	}
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	data, _ := json.Marshal(rows)
	if writeAtomic(filepath.Join(dir, "claude-quota.json"), data) != nil {
		return
	}
	parts := []string{"Claude"}
	for _, q := range rows {
		parts = append(parts, fmt.Sprintf("%s 剩余 %.1f%%", q.Label, max(0, 100-q.Used)))
	}
	fmt.Println(strings.Join(parts, " · "))
}
func desktopLimits(raw []byte) []Quota {
	var rows []Quota
	if !gjson.ValidBytes(raw) {
		return nil
	}
	var newest gjson.Result
	gjson.GetBytes(raw, "samples").ForEach(func(_, sample gjson.Result) bool {
		if sample.Get("t").Int() > newest.Get("t").Int() {
			newest = sample
		}
		return true
	})
	for _, m := range []int64{300, 10080} {
		field := "u.fh"
		if m == 10080 {
			field = "u.sd"
		}
		v := newest.Get(field)
		q := Quota{Claude, windowName(m), "Claude Desktop", v.Float(), newest.Get("t").Int(), 0, m, false}
		if v.Type == gjson.Number && q.valid() {
			rows = append(rows, q)
		}
	}
	return rows
}
func claudeLimits(home, dir string) []Quota {
	paths := []string{filepath.Join(home, "Library", "Application Support", "Claude", "plan-usage-history.json"), filepath.Join(home, "AppData", "Roaming", "Claude", "plan-usage-history.json")}
	for _, root := range []string{filepath.Join(home, "AppData", "Local", "Claude-Data"), filepath.Join(home, "Library", "Application Support", "Claude-Data")} {
		subs, _ := os.ReadDir(root)
		for _, sub := range subs {
			if sub.IsDir() {
				paths = append(paths, filepath.Join(root, sub.Name(), "plan-usage-history.json"))
			}
		}
	}
	var rows []Quota
	_ = json.Unmarshal(quotaFile(filepath.Join(dir, "claude-quota.json"), 32768), &rows)
	for _, p := range paths {
		rows = append(rows, desktopLimits(quotaFile(p, 8<<20))...)
	}
	best := map[int64]Quota{}
	for _, q := range rows {
		if q.Source == Claude && q.valid() && q.At > best[q.Minutes].At {
			best[q.Minutes] = q
		}
	}
	rows = nil
	for _, m := range []int64{300, 10080, 0} {
		if q, ok := best[m]; ok {
			rows = append(rows, q)
		}
	}
	return rows
}
func agLimits(raw []byte, at int64) []Quota {
	if !gjson.ValidBytes(raw) {
		return nil
	}
	u := gjson.GetBytes(raw, "userStatus")
	models := u.Get("cascadeModelConfigData.clientModelConfigs")
	if !models.IsArray() {
		models = gjson.GetBytes(raw, "clientModelConfigs")
	}
	var out []Quota
	models.ForEach(func(_, v gjson.Result) bool {
		frac := v.Get("quotaInfo.remainingFraction")
		r := unixMillis(v.Get("quotaInfo.resetTime").String())
		if frac.Type != gjson.Number || frac.Float() < 0 || frac.Float() > 1 {
			return true
		}
		q := Quota{Antigravity, cleanLabel(v.Get("label").String(), 160), "Antigravity", 100 * (1 - frac.Float()), at, r, 0, false}
		if q.valid() {
			out = append(out, q)
		}
		return len(out) < 100
	})
	if len(out) > 0 {
		for _, key := range []string{"Prompt", "Flow"} {
			v := u.Get("planStatus.available" + key + "Credits")
			q := Quota{Antigravity, key + " Credits", "Antigravity", v.Float(), at, 0, 0, true}
			if v.Type == gjson.Number && q.valid() {
				out = append(out, q)
			}
		}
	}
	return out
}

// Read the official local hub's discovery record. Never send its transient
// per-process header outside the loopback connection or persist it.
func queryHub(ctx context.Context, home string) []Quota {
	root := filepath.Join(home, ".gemini", "antigravity", "daemon")
	files, _ := os.ReadDir(root)
	var hubs []os.FileInfo
	for _, f := range files {
		if !strings.HasPrefix(f.Name(), "hub_") || !strings.HasSuffix(f.Name(), ".json") || !f.Type().IsRegular() {
			continue
		}
		if info, e := f.Info(); e == nil {
			hubs = append(hubs, info)
		}
	}
	sort.Slice(hubs, func(i, j int) bool { return hubs[i].ModTime().After(hubs[j].ModTime()) })
	cl := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, f := range hubs {
		if ctx.Err() != nil {
			break
		}
		var h struct {
			PID, HTTPPort int
			CsrfToken     string
		}
		if json.Unmarshal(quotaFile(filepath.Join(root, f.Name()), 8192), &h) != nil || h.HTTPPort < 1024 || h.HTTPPort > 65535 || h.PID < 1 || len(h.CsrfToken) < 8 {
			continue
		}
		proc, e := os.FindProcess(h.PID)
		if e != nil {
			continue
		}
		alive := runtime.GOOS == "windows" || proc.Signal(syscall.Signal(0)) == nil
		proc.Release()
		if !alive {
			continue
		}
		var summary []Quota
		for _, method := range []string{"RetrieveUserQuotaSummary", "GetUserStatus", "GetCascadeModelConfigData"} {
			req, err := http.NewRequestWithContext(ctx, "POST", "http://127.0.0.1:"+strconv.Itoa(h.HTTPPort)+"/exa.language_server_pb.LanguageServerService/"+method, strings.NewReader("{}"))
			if err != nil {
				break
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Connect-Protocol-Version", "1")
			req.Header.Set("X-Codeium-Csrf-Token", h.CsrfToken)
			resp, e := cl.Do(req)
			if e != nil {
				break
			}
			raw, e := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
			resp.Body.Close()
			if e == nil && resp.StatusCode == 200 {
				if method == "RetrieveUserQuotaSummary" {
					summary = agSummary(raw, time.Now().UnixMilli())
					continue
				}
				if rows := agLimits(raw, time.Now().UnixMilli()); len(rows) > 0 {
					if len(summary) > 0 {
						for _, q := range rows {
							if q.Credits {
								summary = append(summary, q)
							}
						}
						return summary
					}
					return rows
				}
			}
		}
		if len(summary) > 0 {
			return summary
		}
	}
	return nil
}

func agSummary(raw []byte, at int64) (out []Quota) {
	if !gjson.ValidBytes(raw) {
		return nil
	}
	for _, group := range gjson.GetBytes(raw, "response.groups").Array() {
		name := cleanLabel(group.Get("displayName").String(), 120)
		if name == "" {
			continue
		}
		for _, bucket := range group.Get("buckets").Array() {
			m := map[string]int64{"weekly": 10080, "5h": 300}[bucket.Get("window").String()]
			f := bucket.Get("remainingFraction")
			if m == 0 || f.Type != gjson.Number || f.Float() < 0 || f.Float() > 1 {
				continue
			}
			label := windowName(m)
			if m == 10080 {
				label = "周额度"
			}
			q := Quota{Antigravity, name + " · " + label, "Antigravity", 100 * (1 - f.Float()), at, unixMillis(bucket.Get("resetTime").String()), m, false}
			if q.valid() {
				out = append(out, q)
			}
		}
	}
	return
}

func (b *Book) setQuotas(id string, rows []Quota) {
	if len(rows) > 128 {
		return
	}
	for _, q := range rows {
		if !q.valid() {
			return
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.allowances == nil {
		b.allowances = map[string][]Quota{}
	}
	if slices.Equal(b.allowances[id], rows) {
		return
	}
	if len(rows) == 0 {
		delete(b.allowances, id)
	} else {
		b.allowances[id] = rows
	}
	b.version.Add(1)
}
func (b *Book) quotaSnapshot() map[string][]Quota {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := map[string][]Quota{}
	for k, v := range b.allowances {
		out[k] = v
	}
	return out
}
func (a *App) collectQuotas() {
	s := a.scanner
	path := filepath.Join(a.dir, "antigravity-quota.json")
	var ag []Quota
	_ = json.Unmarshal(quotaFile(path, 128<<10), &ag)
	var next, nextCC, lastCC time.Time
	type result struct {
		rows []Quota
		note string
	}
	done := make(chan result, 1)
	busy := false
	var sdk []Quota
	sdkPath := filepath.Join(a.dir, "claude-sdk-quota.json")
	_ = json.Unmarshal(quotaFile(sdkPath, 32768), &sdk)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		force, received := false, false
		select {
		case <-a.ctx.Done():
			return
		case r := <-done:
			received = true
			busy = false
			a.claudeNote.Store(r.note)
			if len(r.rows) > 0 {
				sdk = r.rows
				data, _ := json.Marshal(sdk)
				_ = writeAtomic(sdkPath, data)
			}
		case <-a.quotaRefresh:
			force = true
		case <-timer.C:
		}
		live := a.cfg.get().Live
		if received || live || force || next.IsZero() {
			if !received && (force || live) && !s.customHome && !busy && (time.Now().After(nextCC) || force && time.Since(lastCC) > 10*time.Second) {
				busy = true
				lastCC = time.Now()
				nextCC = lastCC.Add(10 * time.Minute)
				a.claudeNote.Store("正在检查 Claude 额度…")
				go func() { rows, note := probeClaude(a.ctx, s.home); done <- result{rows, note} }()
			}
			if !received && (force || time.Now().After(next)) {
				if !s.customHome {
					ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
					current := queryHub(ctx, s.home)
					cancel()
					if len(current) > 0 {
						ag = current
						raw, _ := json.Marshal(ag)
						_ = writeAtomic(path, raw)
					}
				}
				next = time.Now().Add(30 * time.Second)
			}
			var all []Quota
			for _, v := range a.b.quotas() {
				all = append(all, Quota{Codex, windowName(v.Minutes), "Codex", v.Used, v.At, v.Reset, v.Minutes, false})
			}
			cc := claudeLimits(s.home, a.dir)
			for _, q := range sdk {
				if !q.valid() || q.Source != Claude || q.Via != "Claude Code SDK" {
					continue
				}
				i := slices.IndexFunc(cc, func(old Quota) bool { return old.Minutes == q.Minutes })
				if i < 0 {
					cc = append(cc, q)
				} else if q.At > cc[i].At || (cc[i].Via == "Claude Desktop" && time.Since(time.UnixMilli(q.At)) < 11*time.Minute && q.Reset > time.Now().UnixMilli()) {
					cc[i] = q
				}
			}
			all = append(all, cc...)
			for _, q := range ag {
				if q.Source == Antigravity && q.valid() {
					all = append(all, q)
				}
			}
			a.b.setQuotas("local", all)
		}
		timer.Reset(5 * time.Second)
	}
}
