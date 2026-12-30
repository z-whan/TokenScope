package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenCodeSQLite(t *testing.T) {
	ctx := context.Background()
	home, dir := t.TempDir(), t.TempDir()
	root := filepath.Join(home, ".local", "share", "opencode")
	if e := os.MkdirAll(root, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(root, "opencode.db")
	api, e := loadSQL()
	if e != nil {
		t.Fatal(e)
	}
	var db uintptr
	if rc := api.open(path, &db, 6, 0); rc != 0 {
		t.Fatal(rc)
	}
	defer api.close(db)
	run := func(q string) {
		t.Helper()
		if e := api.query(ctx, db, q, func(func(int32) string) {}); e != nil {
			t.Fatal(e)
		}
	}
	run("PRAGMA journal_mode=WAL")
	run("CREATE TABLE session_v2 (id TEXT PRIMARY KEY,directory TEXT,parent_id TEXT,fork_session_id TEXT,time_created INTEGER,time_updated INTEGER)")
	run("CREATE TABLE session_message (id TEXT,session_id TEXT,type TEXT,time_created INTEGER,time_updated INTEGER,data TEXT)")
	run("CREATE TABLE event (id TEXT,aggregate_id TEXT,type TEXT,created INTEGER,data TEXT)")
	run("CREATE TABLE message (id TEXT,session_id TEXT,time_created INTEGER,time_updated INTEGER,data TEXT)")
	now := time.Now().UnixMilli()
	run(fmt.Sprintf("INSERT INTO session_v2 VALUES ('a','/private/example',null,null,1,%d),('fork','',null,'a',%d,%d)", now, now, now))
	b := emptyBook(dir)
	s := newScanner(home, dir, true, b)
	scan := func(full bool, n int) {
		t.Helper()
		v, err := s.scan(ctx, full)
		if err != nil || len(b.local) != n || v.Warning != "" {
			t.Fatal(v, err, len(b.local))
		}
		for _, d := range v.Sources {
			if d.Source == OpenCode && (d.Databases != 1 || d.Files != 1 || d.ReadErrors != 0) {
				t.Fatal(d)
			}
		}
	}
	scan(true, 0)
	data := `{"model":{"id":"deepseek-v4-pro","providerID":"deepseek"},"tokens":{"input":120,"output":80,"reasoning":40,"cache":{"read":900,"write":8}},"content":["PRIVATE_PROMPT"]}`
	run(fmt.Sprintf("INSERT INTO session_message VALUES ('m1','a','assistant',%d,%d,'%s'),('m2','fork','assistant',%d,%d,'%s'),('m3','a','user',%d,%d,'%s')", now-1, now, data, now-1, now, data, now, now, data))
	scan(false, 1)
	v := b.local[0]
	if v.Model != "deepseek-v4-pro" || v.Project != "example" || v.Sum() != 1148 || v.Think != 40 || v.Read != 900 {
		t.Fatal(v)
	}
	run(fmt.Sprintf(`INSERT INTO event VALUES('t','a','session.usage.recorded.1',%d,'{"tokens":{"input":11,"output":1},"source":"title"}')`, now))
	run(fmt.Sprintf(`INSERT INTO message VALUES('v1','old',%d,%d,'{"role":"assistant","modelID":"deepseek-flash","tokens":{"input":20,"output":2}}')`, now, now))
	scan(false, 3)
	scan(true, 3)
	b2 := emptyBook(dir)
	if e := b2.restore(); e != nil || len(b2.local) != 3 {
		t.Fatal(e)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, indexName))
	if strings.Contains(string(raw), "PRIVATE_PROMPT") || strings.Contains(string(raw), "/private/") {
		t.Fatal("privacy")
	}
}
func TestDeepSeekRates(t *testing.T) {
	for _, tc := range []struct {
		at   string
		peak bool
	}{
		{"2026-12-30T00:59:59Z", false}, {"2026-12-30T01:00:00Z", true}, {"2026-12-30T04:00:00Z", false}, {"2026-12-30T06:00:00Z", true}, {"2026-12-30T10:00:00Z", false}, {"2026-12-26T06:00:00Z", false}, {"2027-01-01T07:00:00Z", false}, {"2027-02-09T06:00:00Z", false}} {
		at := unixMillis(tc.at)
		for _, sample := range []struct {
			name string
			usd  float64
		}{{"deepseek/deepseek-v4-pro", 2.662}, {"deepseek-v4.1-flash-free", .753}, {"deepseek-flash", .753}, {"deepseek-v4-flash", .753}} {
			r, ok := published().lookup(sample.name)
			if !ok {
				t.Fatal(sample.name)
			}
			est := r.estimateAt(Counts{In: 1000000, Read: 1000000, Out: 800000, Think: 200000}, at)
			want := sample.usd
			if tc.peak {
				want *= 2
			}
			if math.Abs(est.USD-want) > 1e-9 {
				t.Fatal(tc, sample, est)
			}
		}
	}
}
