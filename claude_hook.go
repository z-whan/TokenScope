package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (a *App) hookConfig() (string, string, map[string]json.RawMessage, string) {
	root := filepath.Join(a.scanner.home, ".claude")
	if custom := os.Getenv("CLAUDE_CONFIG_DIR"); !a.scanner.customHome && filepath.IsAbs(custom) {
		root = custom
	}
	path := filepath.Join(root, "settings.json")
	exe, e := os.Executable()
	if e != nil || strings.ContainsAny(exe, "$`\"%\r\n!") {
		return path, "", nil, "custom"
	}
	cmd := "\"" + filepath.ToSlash(exe) + "\" --claude-status"
	cfg := map[string]json.RawMessage{}
	raw, e := os.ReadFile(path)
	if e == nil {
		if json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), &cfg) != nil || cfg == nil {
			return path, cmd, nil, "custom"
		}
	} else if !os.IsNotExist(e) {
		return path, cmd, nil, "custom"
	}
	if data, ok := cfg["statusLine"]; ok {
		var x struct{ Type, Command string }
		if json.Unmarshal(data, &x) != nil || x.Type != "command" || x.Command != cmd {
			return path, cmd, cfg, "custom"
		}
		return path, cmd, cfg, "enabled"
	}
	return path, cmd, cfg, "off"
}
func (a *App) hookState() string {
	if a.headless || a.scanner.customHome {
		return "headless"
	}
	_, _, _, state := a.hookConfig()
	return state
}
func (a *App) setHook(enable bool) error {
	a.prefsMu.Lock()
	defer a.prefsMu.Unlock()
	if a.headless {
		return errors.New("无窗口模式无法修改状态栏")
	}
	path, command, cfg, state := a.hookConfig()
	if state == "custom" {
		return errors.New("已有其他状态栏或格式无法安全修改，保留原配置")
	}
	if enable == (state == "enabled") {
		return nil
	}
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	prev, e := os.ReadFile(path)
	if e == nil {
		var check map[string]json.RawMessage
		if json.Unmarshal(bytes.TrimPrefix(prev, []byte("\xef\xbb\xbf")), &check) != nil {
			return errors.New("设置格式不支持")
		}
		one, _ := json.Marshal(check)
		two, _ := json.Marshal(cfg)
		if !bytes.Equal(one, two) {
			return errors.New("设置刚刚变更，请重试")
		}
		// Back up alongside the provider's private settings, never in the sync directory.
		if e = writeAtomic(path+".tokenscope-"+time.Now().Format("20060102-150405.000")+".bak", prev); e != nil {
			return e
		}
	} else if !os.IsNotExist(e) || len(cfg) != 0 {
		return errors.New("无法读取原设置")
	}
	if enable {
		cfg["statusLine"], _ = json.Marshal(map[string]any{"type": "command", "command": command})
	} else {
		delete(cfg, "statusLine")
	}
	out, e := json.MarshalIndent(cfg, "", "  ")
	if e != nil {
		return e
	}
	return writeAtomic(path, append(out, '\n'))
}
