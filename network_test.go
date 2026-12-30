package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func testMesh(t *testing.T, name string) *Mesh {
	t.Helper()
	dir := t.TempDir()
	cfg, e := newConfig(dir)
	if e != nil {
		t.Fatal(e)
	}
	if e := cfg.update(func(c *Config) { c.Name = name; c.Network = true }); e != nil {
		t.Fatal(e)
	}
	m := newMesh(cfg, emptyBook(dir))
	m.listenPort = 0
	m.lookup = func() (string, error) { return "127.0.0.1", nil }
	m.permit = func(ip string) bool { return ip == "127.0.0.1" }
	if e = m.enable(); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(m.disable)
	return m
}
func testRow(i int) Event {
	return Event{ID: uint64(i), At: time.Now().UnixMilli() - int64(i)*1000, Source: Codex, Model: "gpt-6.3-astra", Session: 11, Project: "SecretProject", Kind: primary, Counts: Counts{In: 1500, Read: 2000, Out: 100}}
}
func appendRows(t *testing.T, m *Mesh, start, n int) {
	t.Helper()
	f := newFrame()
	for i := start; i < start+n; i++ {
		f.Rows = append(f.Rows, testRow(i))
	}
	if _, e := m.b.commit(f); e != nil {
		t.Fatal(e)
	}
}
func TestPeerPairAndSync(t *testing.T) {
	a, b := testMesh(t, "win"), testMesh(t, "mac")
	appendRows(t, a, 1, pageRows+14)
	appendRows(t, b, 999999, 1)
	inv, e := a.invite()
	if e != nil {
		t.Fatal(e)
	}
	if err := a.join(inv.Code); err == nil {
		t.Fatal("accepted self")
	}
	if err := b.join(inv.Code); err != nil {
		t.Fatal(err)
	}
	if err := b.join(inv.Code); err == nil {
		t.Fatal("one-time invite was reused")
	}
	aID, bID := a.cfg.get().ID, b.cfg.get().ID
	ap := b.cfg.get().Peers[aID]
	bp := a.cfg.get().Peers[bID]
	b.syncOne(ap)
	a.syncOne(bp)
	rows := b.b.remote[aID]
	if len(rows) != pageRows+14 || len(a.b.remote[bID]) != 1 {
		t.Fatalf("failed two-way sync %v %v", b.status(), a.status())
	}
	if strings.Contains(rows[0].Project, "Secret") || rows[0].Project == "" {
		t.Fatal("missing masking")
	}
	if got := a.delta(Cursor{}, a.cfg.get()); len(got.Rows) != pageRows {
		t.Fatal("page size")
	}
	if d := b.delta(Cursor{}, b.cfg.get()); len(d.Rows) != 1 {
		t.Fatal("peer events were forwarded")
	}
	idx := Cursor{len(rows), b.cursors[aID]}
	if d := a.delta(idx, a.cfg.get()); len(d.Rows) != 0 || d.Cursor != idx {
		t.Fatal("empty incremental update")
	}
	appendRows(t, a, 9000, 1)
	if d := a.delta(idx, a.cfg.get()); len(d.Rows) != 1 || d.From != len(rows) {
		t.Fatal("expected single delta")
	}
	b.syncOne(ap)
	if len(b.b.remote[aID]) != len(rows)+1 {
		t.Fatal("delta not applied")
	}
	reopened := newMesh(b.cfg, emptyBook(b.b.dir))
	reopened.loadPeer(aID)
	if len(reopened.b.remote[aID]) != len(rows)+1 || reopened.cursors[aID] != b.cursors[aID] {
		t.Fatal("incremental cache failed to reopen")
	}
	a.cfg.update(func(c *Config) { c.ShowProjects = true })
	b.syncOne(ap)
	if b.b.remote[aID][0].Project != "SecretProject" {
		t.Fatal("privacy toggle did not replace old view")
	}
	// Simulate a restart with retained offline data.
	fresh := newMesh(b.cfg, emptyBook(b.b.dir))
	fresh.loadPeer(aID)
	if len(fresh.b.remote[aID]) != len(rows)+1 {
		t.Fatal("offline cache missing")
	}
	// The same event on two machines must count once in all-devices mode.
	appendRows(t, b, 1, 1)
	q, e := b.b.report(Filter{Range: "all"}, 1, 10, b.cfg.get().labels(), published(), time.Now())
	if e != nil || q.Duplicates != 1 || q.Totals.Requests != pageRows+16 {
		t.Fatal(e, q.Duplicates, q.Totals.Requests)
	}
	if e := b.forget(aID); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(b.peerPath(aID)); !os.IsNotExist(e) || len(b.b.remote) > 0 {
		t.Fatal("cache retained")
	}
	a.syncOne(bp)
	if a.status().Peers[0].Error == "" {
		t.Fatal("forgotten peer still authorized")
	}
}
func TestPeerBoundaries(t *testing.T) {
	m := testMesh(t, "net")
	for _, ip := range []string{"127.0.0.1", "::1", "10.0.0.2", "0.0.0.0", "100.63.255.255", "100.128.0.0", "http://example.com", "example.org", ""} {
		if isTail(ip) {
			t.Fatal(ip)
		}
	}
	if !isTail("100.111.42.32") {
		t.Fatal("tailnet IP")
	}
	for _, bad := range []string{"TS1-127.0.0.1-443-notvalid", "TS1-192.168.0.1-8080-1234567891234567", "http://example.org"} {
		if m.join(bad) == nil {
			t.Fatal(bad)
		}
	}
	addr := net.JoinHostPort(m.ip, fmt.Sprint(m.port))
	for _, path := range []string{"/api/report", "/", "/v1/usage"} {
		resp, err := http.Post("http://"+addr+path, "application/json", bytes.NewBufferString("{}"))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode < 400 || strings.Contains(string(body), "SecretProject") {
			t.Fatal(path)
		}
	}
	b := testMesh(t, "new")
	inv, _ := m.invite()
	m.mu.Lock()
	m.expires = time.Now().Add(-time.Second)
	m.mu.Unlock()
	if b.join(inv.Code) == nil {
		t.Fatal("expired invitation")
	}
	inv, _ = m.invite()
	m.revoke()
	if b.join(inv.Code) == nil {
		t.Fatal("revocation")
	}
}

func TestSyncDisabledWhileRetryQueued(t *testing.T) {
	m := testMesh(t, "local")
	a := &App{cfg: m.cfg, mesh: m, b: m.b}
	settings := m.cfg.get().Settings
	settings.Network = false
	if e := a.preferences(settings); e != nil {
		t.Fatal(e)
	}
	if e := m.start(context.Background()); e != nil || m.status().Active {
		t.Fatal("stale automatic retry re-enabled sharing", e)
	}
	if _, e := m.invite(); e == nil {
		t.Error("created invite while disabled")
	}
}
