package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAllowances(t *testing.T) {
	now := time.Now().UnixMilli()
	q := statusLimits([]byte(`{"rate_limits":{"five_hour":{"used_percentage":0,"resets_at":1798628100},"seven_day":{"used_percentage":74}}}`), now)
	if len(q) != 2 || q[0].Reset != 1798628100000 || q[1].Used != 74 {
		t.Fatal(q)
	}
	ag := agLimits([]byte(`{"userStatus":{"planStatus":{"availableFlowCredits":100},"cascadeModelConfigData":{"clientModelConfigs":[{"label":"Neon","quotaInfo":{"remainingFraction":0.25,"resetTime":"2026-12-30T10:51:01Z"}},{"label":"Unknown","quotaInfo":{}}]}}}`), now)
	if len(ag) != 2 || ag[0].Used != 75 || !ag[1].Credits || ag[0].Reset == 0 {
		t.Fatal(ag)
	}
	if len(agLimits([]byte(`{"clientModelConfigs":[{"label":"Empty","quotaInfo":{"remainingFraction":0}}]}`), now)) != 1 {
		t.Fatal("zero")
	}
	d := desktopLimits([]byte(`{"samples":[{"t":1798560359404,"u":{"fh":2,"sd":52}},{"t":1797978230147,"u":{"fh":43,"sd":60}}]}`))
	if len(d) != 2 || d[0].Used != 2 || d[1].Used != 52 || d[0].Reset != 0 {
		t.Fatal(d)
	}
	a, b := testMesh(t, "first"), testMesh(t, "second")
	a.b.setQuotas("local", ag)
	inv, _ := a.invite()
	if err := b.join(inv.Code); err != nil {
		t.Fatal(err)
	}
	id := a.cfg.get().ID
	peer := b.cfg.get().Peers[id]
	b.syncOne(peer)
	if len(b.b.quotaSnapshot()[id]) != 2 {
		t.Fatal("no peer quotas")
	}
	if len(b.delta(Cursor{}, b.cfg.get()).Quotas) > 0 {
		t.Fatal("forwarded quotas")
	}
	a.b.setQuotas("local", q)
	b.syncOne(peer)
	if b.b.quotaSnapshot()[id][0].Source != Claude {
		t.Fatal("did not update without new usage")
	}
	if e := b.forget(id); e != nil || len(b.b.quotaSnapshot()) != 0 {
		t.Fatal(e)
	}
}
func TestStatusHook(t *testing.T) {
	home := t.TempDir()
	a := App{scanner: &Scanner{home: home, customHome: true}}
	p := filepath.Join(home, ".claude", "settings.json")
	os.MkdirAll(filepath.Dir(p), 0700)
	os.WriteFile(p, []byte(`{"preserve":true}`), 0600)
	if e := a.setHook(true); e != nil {
		t.Fatal(e)
	}
	_, _, _, s := a.hookConfig()
	if s != "enabled" {
		t.Fatal(s)
	}
	if e := a.setHook(false); e != nil {
		t.Fatal(e)
	}
	data, _ := os.ReadFile(p)
	if !json.Valid(data) || !strings.Contains(string(data), "preserve") || strings.Contains(string(data), "statusLine") {
		t.Fatal(string(data))
	}
	existing := `{"statusLine":{"type":"command","command":"my-line"}}`
	os.WriteFile(p, []byte(existing), 0600)
	if a.setHook(true) == nil {
		t.Fatal("replaced existing status line")
	}
	data, _ = os.ReadFile(p)
	if string(data) != existing {
		t.Fatal("changed custom status line")
	}
}
