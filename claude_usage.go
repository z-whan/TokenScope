package main

import (
	"context"
	"github.com/tidwall/gjson"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Only structured quota events, never model text. MultiAgentHUB src/quota.mjs
// reports fractions in unifiedWindows, unlike statusLine percentages.
func claudeUsageRows(raw []byte, at int64) (rows []Quota) {
	if !gjson.ValidBytes(raw) {
		return nil
	}
	o := gjson.ParseBytes(raw)
	event := o.Get("type").String() == "rate_limit_event"
	if !event && (o.Get("type").String() != "control_response" || o.Get("response.request_id").String() != "usage" || o.Get("response.subtype").String() != "success") {
		return nil
	}
	for _, w := range []struct {
		k string
		m int64
	}{{"five_hour", 300}, {"seven_day", 10080}} {
		v := o.Get("response.response.rate_limits." + w.k)
		if event {
			info := o.Get("rate_limit_info")
			v = info.Get("unifiedWindows." + w.k)
			if !v.Exists() && info.Get("rateLimitType").String() == w.k {
				v = info
			}
		}
		u := v.Get("used_percentage")
		reset := v.Get("resets_at")
		if event {
			reset = v.Get("resetsAt")
			u = v.Get("utilization")
		} else if !u.Exists() {
			u = v.Get("utilization")
		}
		if u.Type != gjson.Number {
			continue
		}
		used := u.Float()
		if event {
			if used > 1 {
				continue
			}
			used *= 100
		}
		q := Quota{Claude, windowName(w.m), "Claude Code SDK", used, at, unixMillis(reset.String()), w.m, false}
		if used <= 100 && q.valid() {
			rows = append(rows, q)
		}
	}
	return
}

func probeClaude(parent context.Context, home string) ([]Quota, string) {
	var exe string
	var newest time.Time
	for _, pattern := range []string{".local/bin/claude", ".local/bin/claude.exe", "AppData/Local/Claude-Data/*/claude-code/*/*/claude.exe", "Library/Application Support/Claude/claude-code/*/*/claude"} {
		paths, _ := filepath.Glob(filepath.Join(home, pattern))
		for _, p := range paths {
			if f, e := os.Stat(p); e == nil && f.Mode().IsRegular() && f.ModTime().After(newest) {
				exe = p
				newest = f.ModTime()
			}
		}
		if exe != "" {
			break
		}
	}
	if exe == "" {
		return nil, "未找到独立 Claude Code，使用桌面历史或状态栏。"
	}
	ctx, cancel := context.WithTimeout(parent, 18*time.Second)
	defer cancel()
	dir, e := os.MkdirTemp("", "tokenscope-usage-")
	if e != nil {
		return nil, "查询环境不可用"
	}
	defer os.Remove(dir)
	auth := exec.CommandContext(ctx, exe, "auth", "status", "--json")
	hideConsole(auth)
	auth.Dir = dir
	status, _ := auth.Output()
	if v := gjson.GetBytes(status, "loggedIn"); v.Type == gjson.False {
		return nil, "Claude Code CLI 未登录。可在 Claude Code 终端执行 claude auth login。"
	}
	cmd := exec.CommandContext(ctx, exe, "--print", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--no-session-persistence", "--strict-mcp-config", "--tools", "", "--setting-sources", "user")
	hideConsole(cmd)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(`{"type":"control_request","request_id":"init","request":{"subtype":"initialize"}}
{"type":"control_request","request_id":"usage","request":{"subtype":"get_usage"}}
`)
	cmd.WaitDelay = time.Second
	raw, err := cmd.Output()
	for _, line := range strings.Split(string(raw), "\n") {
		if rows := claudeUsageRows([]byte(line), time.Now().UnixMilli()); len(rows) > 0 {
			return rows, "Claude Code 已返回订阅额度。"
		}
	}
	if err != nil {
		return nil, "Claude Code 查询失败，保留上次快照。"
	}
	return nil, "Claude Code 未返回订阅额度。桌面登录与终端登录可能不同。"
}
