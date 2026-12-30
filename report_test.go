package main

import (
	"encoding/csv"
	"math"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestOfficialEstimate(t *testing.T) {
	p := published()
	cases := []struct {
		name  string
		usage Counts
		want  float64
		long  int
	}{
		{"gpt-6.3-astra", Counts{In: 100000, Read: 172000, Out: 5000, Think: 5000}, (8*100000 + 0.4*172000 + 40*10000) / 1e6, 0},
		{"gpt-6.3-astra", Counts{In: 100001, Read: 172000, Out: 5000, Think: 5000}, (16*100001 + 0.8*172000 + 60*10000) / 1e6, 1},
		{"claude-opus-5-6", Counts{In: 1000000, Read: 1000000, Write: 1000000, Long: 1000000, Out: 500000, Think: 500000}, 37.2, 0},
		{"claude-opus-5.5", Counts{In: 10, Read: 100, Write: 10, Long: 20, Out: 10}, .00047, 0},
		{"claude-haiku-5-5", Counts{In: 120000, Out: 1000}, .0625, 1},
		{"gemini-4-neon-medium", Counts{In: 10000, Read: 50000, Out: 10000}, .1875, 0},
		{"gemini-4-hydrogen-tiered-high", Counts{In: 10000, Read: 50000, Out: 10000}, .09375, 0},
		{"openai/gpt-5.4-2026-03-05", Counts{In: 100000, Read: 100000, Out: 1000}, .29, 0},
	}
	for _, c := range cases {
		rate, ok := p.lookup(c.name)
		if !ok {
			t.Fatal(c.name)
		}
		v := rate.estimate(c.usage)
		if math.Abs(v.USD-c.want) > 1e-9 || v.LongContext != c.long || v.Priced != c.usage.Sum() || math.Abs(v.USD-v.InputUSD-v.OutputUSD-v.WriteUSD-v.ReadUSD) > 1e-9 {
			t.Errorf("%s %+v want %.8f", c.name, v, c.want)
		}
	}
	for _, s := range []string{"gpt-6.3-astra-free", "codex-auto-review", "gemini-helium-high", "claude-unknown"} {
		if _, ok := p.lookup(s); ok {
			t.Errorf("guessed rate for %s", s)
		}
	}
	custom := withOverrides(map[string]Rate{"model": {Model: "gemini-helium-high", In: 2, Read: .1, Out: 20}})
	r, ok := custom.lookup("gemini-helium-high")
	if !ok || !r.Manual {
		t.Fatal("override")
	}
}
func TestLocalClockBoundaryAndReport(t *testing.T) {
	zone := time.FixedZone("test", 9*3600)
	now := time.Date(2026, 12, 30, 8, 12, 0, 0, zone)
	b := emptyBook(t.TempDir())
	times := []string{"2026-12-29T14:59:59Z", "2026-12-29T15:00:00Z", "2026-12-29T23:11:40Z", "2026-12-15T01:00:00Z", "2026-12-28T19:00:00Z"}
	for idx, ts := range times {
		v := testRow(idx + 1)
		v.At = unixMillis(ts)
		if idx == 2 {
			v.Source = Claude
			v.Model = "unpriced"
			v.Session = 55
		}
		b.merge(Frame{Rows: []Event{v}})
	}
	rep, e := b.report(Filter{Range: "today"}, 1, 1, nil, published(), now)
	if e != nil {
		t.Fatal(e)
	}
	if rep.Totals.Total != 7200 || rep.Totals.Priced != 3600 || rep.Totals.Requests != 2 || rep.Today.Total != 7200 || rep.Yesterday.Total != 7200 || rep.All.Total != 18000 || rep.Previous.Total != 3600 || rep.Minute.Total != 3600 || rep.Week.Total != 14400 {
		t.Fatalf("today %+v / previous %+v / week %+v", rep.Today, rep.Previous, rep.Week)
	}
	if len(rep.Series) != 24 || rep.Series[0].Total != 3600 || rep.Series[8].Total != 3600 || rep.Heat[2][0] != 3600 || rep.Zone != "UTC+09:00" {
		t.Fatalf("series on local day: %v", rep.Series)
	}
	if len(rep.Details) != 1 || rep.Details[0].App != Claude || rep.Pages != 2 || rep.P95 != 3600 || rep.Sessions != 2 {
		t.Fatal("paging")
	}
	for _, f := range []Filter{{Range: "custom", From: "2026-12-30", To: "2026-12-30", Source: Codex}, {Range: "7d", Model: "unpriced"}, {Range: "all", Session: shortID(55)}, {Range: "month", Search: "UnPRICED"}, {Range: "24h", Hour: "1798556400000"}} {
		r, e := b.report(f, 1, 10, nil, published(), now)
		if e != nil || r.Totals.Requests != 1 {
			t.Errorf("query %+v count %d err %v", f, r.Totals.Requests, e)
		}
	}
	for _, f := range []Filter{{Range: "unknown"}, {Range: "custom", From: "2026-02-31", To: "2026-04-01"}, {Range: "custom", From: "2026-10-30", To: "2026-09-29"}} {
		if _, err := f.period(now, now); err == nil {
			t.Errorf("bad range allowed %+v", f)
		}
	}
	all, e := b.report(parseFilter(url.Values{"range": {"all"}}), 4, 2, nil, published(), now)
	if e != nil || all.BusyDays != 3 || all.Page != 3 || all.Totals.Sum() != all.All.Total || all.Days != 16 {
		t.Errorf("all: %v %d %d %d", e, all.BusyDays, all.Page, all.Days)
	}
	single, e := b.report(Filter{Range: "all", Source: Claude}, 1, 10, nil, published(), now)
	if e != nil || single.Days != 1 || single.Start != "2026-12-30" || single.Totals.Total != 3600 ||
		len(single.Apps) != 1 || len(single.CardApps) != 2 || single.CardApps[0].Total != 14400 {
		t.Error("comparing apps must not extend the time range of the selected app")
	}
}
func TestExportAndPrivacy(t *testing.T) {
	dir := t.TempDir()
	book := emptyBook(dir)
	c := Config{Settings: Settings{Name: "=test"}}
	v := testRow(1)
	v.Project = "@formula"
	v.Model = "+bad"
	v.Source = Imported
	if _, err := book.commit(Frame{Rows: []Event{v}}); err != nil {
		t.Fatal(err)
	}
	a := &App{dir: dir, b: book}
	file, e := a.export(Filter{Range: "all"}, c)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := os.ReadFile(file)
	body := strings.TrimPrefix(string(raw), "\ufeff")
	rows, e := csv.NewReader(strings.NewReader(body)).ReadAll()
	if e != nil || len(rows) != 2 || rows[1][1] != "'=test" || rows[1][5] != "'@formula" || rows[1][3] != "'+bad" || rows[1][len(rows[1])-1] != "" {
		t.Fatal(e, rows)
	}
}

func TestQuickTrayTotals(t *testing.T) {
	b := emptyBook(t.TempDir())
	a := &App{b: b}
	row := testRow(781)
	row.At = time.Now().UnixMilli()
	b.merge(Frame{Rows: []Event{row}})
	if q := a.quick(); q.total != "本机今日 3600 tokens" || q.split != "Codex 3600" {
		t.Fatal(q)
	}
	other := row
	other.Source = Claude
	other.ID++
	old := other
	old.ID++
	old.At = dateFloor(time.Now()).UnixMilli() - 1
	b.setRemote("test", []Event{row, other, old})
	if q := a.quick(); q.total != "汇总今日 7200 tokens" || q.split != "Claude Code 3600 · Codex 3600" {
		t.Fatal(q)
	}
}
