package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var tailnet = netip.MustParsePrefix("100.64.0.0/10")
var safeTag = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,64}$`)

func isTail(ip string) bool {
	a, e := netip.ParseAddr(ip)
	return e == nil && a.Is4() && tailnet.Contains(a)
}
func localTailscale() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	paths := []string{"tailscale"}
	switch runtime.GOOS {
	case "darwin":
		paths = []string{"/Applications/Tailscale.app/Contents/MacOS/Tailscale", "/opt/homebrew/bin/tailscale", "/usr/local/bin/tailscale", "tailscale"}
	case "windows":
		paths = []string{filepath.Join(os.Getenv("ProgramFiles"), "Tailscale", "tailscale.exe"), "tailscale.exe"}
	}
	for _, p := range paths {
		cmd := exec.CommandContext(ctx, p, "ip", "-4")
		hideConsole(cmd)
		raw, err := cmd.Output()
		if err == nil && isTail(strings.TrimSpace(string(raw))) {
			return strings.TrimSpace(string(raw)), nil
		}
	}
	// A Windows service can be active even if the CLI isn't on PATH.
	devs, _ := net.Interfaces()
	for _, nic := range devs {
		if !strings.Contains(strings.ToLower(nic.Name), "tailscale") || nic.Flags&net.FlagUp == 0 {
			continue
		}
		list, _ := nic.Addrs()
		for _, a := range list {
			ip, _, err := net.ParseCIDR(a.String())
			if err == nil && isTail(ip.String()) {
				return ip.String(), nil
			}
		}
	}
	return "", errors.New("未找到已连接的 Tailscale IPv4，请先连接 Tailscale")
}

type PeerStatus struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	IP      string `json:"ip"`
	OS      string `json:"os"`
	Last    int64  `json:"last"`
	Count   int    `json:"count"`
	Error   string `json:"error,omitempty"`
	Syncing bool   `json:"syncing"`
}
type NetStatus struct {
	Active bool         `json:"active"`
	IP     string       `json:"ip"`
	Port   int          `json:"port"`
	Error  string       `json:"error,omitempty"`
	Peers  []PeerStatus `json:"peers"`
}
type Invite struct {
	Code    string `json:"code"`
	Expires int64  `json:"expires"`
}
type Mesh struct {
	cfg         *ConfigFile
	b           *Book
	mu          sync.Mutex
	lifecycle   sync.Mutex
	server      *http.Server
	ip          string
	port        int
	warning     string
	pin         string
	expires     time.Time
	states      map[string]PeerStatus
	cursors     map[string]string
	lookup      func() (string, error)
	permit      func(string) bool
	listenPort  int
	kick        chan struct{}
	chainMu     sync.Mutex
	chain       []uint64
	change      uint64
	projectMode bool
	ctx         context.Context
	cancel      context.CancelFunc
}

func newMesh(c *ConfigFile, b *Book) *Mesh {
	m := &Mesh{cfg: c, b: b, states: map[string]PeerStatus{}, cursors: map[string]string{},
		lookup: localTailscale, permit: isTail, listenPort: peerPort, kick: make(chan struct{}, 1)}
	for id, peer := range c.get().Peers {
		if safeTag.MatchString(id) && id == peer.ID && isTail(peer.IP) {
			m.loadPeer(id)
		}
	}
	return m
}
func (m *Mesh) status() NetStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := NetStatus{m.server != nil, m.ip, m.port, m.warning, []PeerStatus{}}
	for id, p := range m.cfg.get().Peers {
		st := m.states[id]
		st.ID = id
		st.Name = p.Name
		st.IP = p.IP
		st.OS = p.OS
		v.Peers = append(v.Peers, st)
	}
	sort.Slice(v.Peers, func(i, j int) bool { return v.Peers[i].Name < v.Peers[j].Name })
	return v
}
func (m *Mesh) wake() {
	select {
	case m.kick <- struct{}{}:
	default:
	}
}
func (m *Mesh) enable() error {
	return m.start(nil)
}

// An automatic retry may already have been queued when the user turns
// sharing off. Check the latest preference with the listener lock held.
func (m *Mesh) start(auto context.Context) error {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	if auto != nil && (auto.Err() != nil || !m.cfg.get().Network) {
		return nil
	}
	m.mu.Lock()
	if m.server != nil {
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()
	ip, e := m.lookup()
	if e != nil || !m.permit(ip) {
		if e == nil {
			e = errors.New("无法确认 Tailscale 地址")
		}
		m.mu.Lock()
		m.warning = e.Error()
		m.mu.Unlock()
		return e
	}
	ls, e := net.Listen("tcp4", net.JoinHostPort(ip, strconv.Itoa(m.listenPort)))
	if e != nil {
		e = errors.New("无法在 Tailscale 地址上开启同步，请检查端口占用或 Tailscale 状态")
		m.mu.Lock()
		m.warning = e.Error()
		m.mu.Unlock()
		return e
	}
	srv := &http.Server{Handler: http.HandlerFunc(m.serve), ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 12 << 10}
	m.mu.Lock()
	m.ip = ip
	m.port = ls.Addr().(*net.TCPAddr).Port
	m.warning = ""
	m.server = srv
	m.ctx, m.cancel = context.WithCancel(context.Background())
	m.mu.Unlock()
	go func() {
		if e := srv.Serve(ls); e != nil && !errors.Is(e, http.ErrServerClosed) {
			m.mu.Lock()
			if m.server == srv {
				m.server = nil
				m.warning = "同步监听已中断"
				m.cancel()
			}
			m.mu.Unlock()
		}
	}()
	m.wake()
	return nil
}
func (m *Mesh) disable() {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.mu.Lock()
	srv := m.server
	m.server = nil
	m.ip = ""
	m.port = 0
	m.pin = ""
	m.warning = ""
	if m.cancel != nil {
		m.cancel()
	}
	m.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
}
func (m *Mesh) invite() (Invite, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.server == nil {
		return Invite{}, errors.New("请先开启 Tailscale 同步")
	}
	m.pin = secret(24)
	m.expires = time.Now().Add(10 * time.Minute)
	return Invite{fmt.Sprintf("TS1-%s-%d-%s", m.ip, m.port, m.pin), m.expires.UnixMilli()}, nil
}
func (m *Mesh) revoke() { m.mu.Lock(); m.pin = ""; m.mu.Unlock() }
func (m *Mesh) forget(id string) error {
	if !safeTag.MatchString(id) {
		return errors.New("设备编号无效")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.cfg.get().Peers[id]; !ok {
		return errors.New("找不到设备")
	}
	if e := m.cfg.update(func(c *Config) { delete(c.Peers, id) }); e != nil {
		return e
	}
	delete(m.states, id)
	delete(m.cursors, id)
	m.b.setRemote(id, nil)
	m.b.setQuotas(id, nil)
	if e := os.Remove(m.peerPath(id)); e != nil && !os.IsNotExist(e) {
		return errors.New("已解除配对，缓存文件未能移除")
	}
	return nil
}

type handshake struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	OS   string `json:"os"`
	Port int    `json:"port"`
	Key  string `json:"key"`
}

func (h handshake) valid() bool {
	return h.Port >= 1024 && h.Port <= 65535 && h.Name != "" && h.Name == cleanLabel(h.Name, 80) && safeTag.MatchString(h.ID) && safeTag.MatchString(h.Key) && (h.OS == "windows" || h.OS == "darwin" || h.OS == "linux")
}
func secretMatch(a, b string) bool {
	return len(a) >= 16 && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
func (m *Mesh) serve(w http.ResponseWriter, r *http.Request) {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !m.permit(ip) || r.Method != http.MethodPost || r.Header.Get("Origin") != "" || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "forbidden", 403)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/v1/join" {
		var req handshake
		if json.NewDecoder(r.Body).Decode(&req) != nil || !req.valid() {
			http.Error(w, "invalid", 400)
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		c := m.cfg.get()
		if m.server == nil || req.ID == c.ID || !time.Now().Before(m.expires) || !secretMatch(m.pin, req.Key) || len(c.Peers) >= 24 {
			http.Error(w, "denied", 403)
			return
		}
		key := secret(32)
		p := Peer{req.ID, req.Name, ip, req.Port, key, req.OS}
		if e := m.cfg.update(func(c *Config) { c.Peers[req.ID] = p }); e != nil {
			http.Error(w, "not saved", 500)
			return
		}
		m.pin = ""
		_ = json.NewEncoder(w).Encode(handshake{c.ID, c.Name, runtime.GOOS, m.port, key})
		m.wake()
		return
	}
	if r.URL.Path != "/v1/usage" {
		http.NotFound(w, r)
		return
	}
	c := m.cfg.get()
	p, ok := c.Peers[r.Header.Get("X-TokenScope-Device")]
	if !c.Network || !ok || p.IP != ip || !secretMatch("Bearer "+p.Key, r.Header.Get("Authorization")) {
		http.Error(w, "denied", 403)
		return
	}
	var since Cursor
	if json.NewDecoder(r.Body).Decode(&since) != nil || since.Count < 0 {
		http.Error(w, "invalid", 400)
		return
	}
	part := m.delta(since, c)
	if len(part.Rows) > 8 {
		w.Header().Set("Content-Encoding", "gzip")
		z, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
		defer z.Close()
		_ = json.NewEncoder(z).Encode(part)
	} else {
		_ = json.NewEncoder(w).Encode(part)
	}
}

// Only an authenticated Tailscale peer may serve metrics. No environment
// proxies, DNS, cross-host redirects, arbitrary URLs, or admin routes.
func (m *Mesh) post(ctx context.Context, ip string, port int, route, key string, in, out any) error {
	if !m.permit(ip) || port < 1024 || port > 65535 {
		return errors.New("需要有效的 Tailscale 地址")
	}
	payload, e := json.Marshal(in)
	if e != nil {
		return e
	}
	m.mu.Lock()
	local := m.ip
	active := m.server != nil
	m.mu.Unlock()
	if !active {
		return errors.New("同步已关闭")
	}
	d := net.Dialer{Timeout: 4 * time.Second, LocalAddr: &net.TCPAddr{IP: net.ParseIP(local)}}
	tr := &http.Transport{DialContext: d.DialContext, DisableKeepAlives: true, MaxResponseHeaderBytes: 8192}
	client := &http.Client{Timeout: 18 * time.Second, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	url := "http://" + net.JoinHostPort(ip, strconv.Itoa(port)) + route
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("X-TokenScope-Device", m.cfg.get().ID)
	}
	resp, e := client.Do(req)
	if e != nil {
		return errors.New("无法连接设备，请检查两端 Tailscale、程序及入站权限")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 403 {
		return errors.New("配对码已失效或对端已解除配对")
	}
	if resp.StatusCode != 200 {
		return errors.New("对端拒绝了同步请求")
	}
	if e = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out); e != nil {
		return errors.New("对端返回的数据无效")
	}
	return nil
}
func (m *Mesh) join(code string) error {
	parts := strings.SplitN(strings.TrimSpace(code), "-", 4)
	if len(parts) != 4 || parts[0] != "TS1" || !safeTag.MatchString(parts[3]) || !m.permit(parts[1]) {
		return errors.New("请粘贴另一台电脑生成的完整配对码")
	}
	ip := parts[1]
	port, _ := strconv.Atoi(parts[2])
	m.mu.Lock()
	own := m.ip
	ownPort := m.port
	ctx := m.ctx
	active := m.server != nil
	m.mu.Unlock()
	if !active {
		return errors.New("请先开启 Tailscale 同步")
	}
	if ip == own && port == ownPort {
		return errors.New("这是本机的配对码")
	}
	c := m.cfg.get()
	var h handshake
	if err := m.post(ctx, ip, port, "/v1/join", "", handshake{c.ID, c.Name, runtime.GOOS, ownPort, parts[3]}, &h); err != nil {
		return err
	}
	if !h.valid() || h.ID == c.ID || h.Port != port {
		return errors.New("配对响应无效")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.server == nil {
		return errors.New("同步已关闭")
	}
	if err := m.cfg.update(func(c *Config) { c.Peers[h.ID] = Peer{h.ID, h.Name, ip, port, h.Key, h.OS} }); err != nil {
		return err
	}
	m.wake()
	return nil
}
