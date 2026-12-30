package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

const peerPort = 47483
const uiPort = 47482

func secret(n int) string {
	raw := make([]byte, n)
	_, _ = rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}

type Peer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	IP   string `json:"ip"`
	Port int    `json:"port"`
	Key  string `json:"key"`
	OS   string `json:"os"`
}
type Settings struct {
	Name         string `json:"name"`
	Live         bool   `json:"live"`
	Seconds      int    `json:"seconds"`
	Network      bool   `json:"network"`
	Startup      bool   `json:"startup"`
	Hotkey       bool   `json:"hotkey"`
	ShowProjects bool   `json:"showProjects"`
}
type Config struct {
	Settings
	ID    string          `json:"id"`
	Salt  string          `json:"salt"`
	Peers map[string]Peer `json:"peers"`
	Rates map[string]Rate `json:"rates"`
}
type ConfigFile struct {
	mu   sync.RWMutex
	file string
	c    Config
}

func newConfig(dir string) (*ConfigFile, error) {
	name, _ := os.Hostname()
	cfg := &ConfigFile{file: filepath.Join(dir, "settings.json"), c: Config{
		Settings: Settings{Name: cleanLabel(choose(name, runtime.GOOS), 80), Live: true, Seconds: 2, Hotkey: runtime.GOOS == "windows"},
		ID:       secret(15), Salt: secret(24), Peers: map[string]Peer{}, Rates: map[string]Rate{},
	}}
	raw, err := os.ReadFile(cfg.file)
	if err == nil {
		if e := json.Unmarshal(raw, &cfg.c); e != nil || cfg.c.ID == "" || cfg.c.Salt == "" {
			return nil, errors.New("settings.json 格式无效，请检查设置文件")
		}
		if cfg.c.Seconds < 1 || cfg.c.Seconds > 60 {
			cfg.c.Seconds = 2
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if cfg.c.Peers == nil {
		cfg.c.Peers = map[string]Peer{}
	}
	if cfg.c.Rates == nil {
		cfg.c.Rates = map[string]Rate{}
	}
	if os.IsNotExist(err) {
		if e := cfg.save(cfg.c); e != nil {
			return nil, e
		}
	}
	return cfg, nil
}
func (cfg *ConfigFile) save(c Config) error {
	raw, e := json.MarshalIndent(c, "", "  ")
	if e != nil {
		return e
	}
	return writeAtomic(cfg.file, raw)
}
func (cfg *ConfigFile) get() Config {
	cfg.mu.RLock()
	defer cfg.mu.RUnlock()
	// Maps are immutable after publication.
	return cfg.c
}
func (cfg *ConfigFile) update(fn func(*Config)) error {
	cfg.mu.Lock()
	defer cfg.mu.Unlock()
	c := cfg.c
	c.Peers = make(map[string]Peer, len(cfg.c.Peers))
	for k, v := range cfg.c.Peers {
		c.Peers[k] = v
	}
	c.Rates = make(map[string]Rate, len(cfg.c.Rates))
	for k, v := range cfg.c.Rates {
		c.Rates[k] = v
	}
	fn(&c)
	if err := cfg.save(c); err != nil {
		return err
	}
	cfg.c = c
	return nil
}
func (c Config) labels() map[string]string {
	m := map[string]string{"local": c.Name}
	for id, peer := range c.Peers {
		m[id] = peer.Name
	}
	return m
}
