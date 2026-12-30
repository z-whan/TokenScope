package main

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const dayFormat = "2006-01-02"

type Filter struct {
	Range   string `json:"range"`
	Device  string `json:"device"`
	Source  string `json:"source"`
	Model   string `json:"model"`
	Vendor  string `json:"vendor"`
	Project string `json:"project"`
	Kind    string `json:"kind"`
	Session string `json:"session"`
	Search  string `json:"q"`
	From    string `json:"from"`
	To      string `json:"to"`
	Hour    string `json:"hour"`
}

func parseFilter(v url.Values) Filter {
	return Filter{Range: choose(v.Get("range"), "7d"), Device: v.Get("device"), Source: v.Get("source"), Model: v.Get("model"), Vendor: v.Get("vendor"), Project: v.Get("project"), Kind: v.Get("kind"), Session: v.Get("session"), Search: v.Get("q"), From: v.Get("from"), To: v.Get("to"), Hour: v.Get("hour")}
}
func vendor(model string) string {
	m := strings.ToLower(model)
	if i := strings.LastIndexByte(m, '/'); i >= 0 {
		m = m[i+1:]
	}
	switch {
	case strings.HasPrefix(m, "gpt-"), strings.HasPrefix(m, "codex-"), strings.HasPrefix(m, "o3"), strings.HasPrefix(m, "o4"):
		return "OpenAI"
	case strings.HasPrefix(m, "claude-"):
		return "Anthropic"
	case strings.HasPrefix(m, "gemini-"), strings.HasPrefix(m, "gemma-"):
		return "Google"
	case strings.HasPrefix(m, "deepseek-"):
		return "DeepSeek"
	case strings.HasPrefix(m, "qwen"):
		return "Qwen"
	case strings.HasPrefix(m, "kimi-"), strings.HasPrefix(m, "moonshot-"):
		return "Moonshot AI"
	case strings.HasPrefix(m, "glm-"):
		return "Z.ai"
	case strings.HasPrefix(m, "grok-"):
		return "xAI"
	}
	return unknown
}

type period struct {
	start, stop, prevStart, prevStop time.Time
	hourly, monthly                  bool
	days                             int
}

func dateFloor(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}
func ordinal(t time.Time) int {
	return int(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC).Unix() / 86400)
}
func (q Filter) period(now, oldest time.Time) (period, error) {
	today := dateFloor(now)
	tomorrow := today.AddDate(0, 0, 1)
	start, stop := today, tomorrow
	switch q.Range {
	case "today":
	case "yesterday":
		start = today.AddDate(0, 0, -1)
		stop = today
	case "24h":
		edge := now.Add(-24 * time.Hour)
		return period{edge, now.Add(time.Millisecond), edge.Add(-24 * time.Hour), edge, true, false, 1}, nil
	case "7d":
		start = today.AddDate(0, 0, -6)
	case "30d":
		start = today.AddDate(0, 0, -29)
	case "week":
		start = today.AddDate(0, 0, -(int(today.Weekday())+6)%7)
	case "month":
		start = today.AddDate(0, 0, 1-today.Day())
	case "year":
		start = time.Date(today.Year(), 1, 1, 0, 0, 0, 0, today.Location())
	case "all":
		if !oldest.IsZero() && oldest.Before(today) {
			start = dateFloor(oldest)
		}
	case "custom":
		var e1, e2 error
		start, e1 = time.ParseInLocation(dayFormat, q.From, now.Location())
		stop, e2 = time.ParseInLocation(dayFormat, q.To, now.Location())
		if e1 != nil || e2 != nil || stop.Before(start) || start.Year() < 2015 || stop.Year() > 2099 || ordinal(stop)-ordinal(start) > 3653 {
			return period{}, errors.New("请选择有效的起止日期，跨度不超过 10 年")
		}
		stop = stop.AddDate(0, 0, 1)
	default:
		return period{}, errors.New("时间范围无效")
	}
	days := ordinal(stop) - ordinal(start)
	p := period{start, stop, start.AddDate(0, 0, -days), start, days == 1, days > 120, days}
	if stop.After(now) && !start.After(now) {
		p.prevStop = now.AddDate(0, 0, -days).Add(time.Millisecond)
	}
	if q.Range == "all" {
		p.prevStart = start
		p.prevStop = start
	}
	return p, nil
}
func (q Filter) match(r Event, device string) bool {
	if q.Vendor != "" && vendor(r.Model) != q.Vendor {
		return false
	}
	if q.Hour != "" {
		h, err := strconv.ParseInt(q.Hour, 10, 64)
		if err != nil || r.At < h || r.At-h >= 3600000 {
			return false
		}
	}
	if q.Device != "" && q.Device != device || q.Source != "" && q.Source != r.Source || q.Model != "" && q.Model != r.Model || q.Kind != "" && q.Kind != r.Kind {
		return false
	}
	if q.Project != "" && q.Project != choose(r.Project, unknown) {
		return false
	}
	if q.Session != "" && q.Session != shortID(r.Session) {
		return false
	}
	if q.Search != "" && !strings.Contains(strings.ToLower(r.Model+" "+r.Source+" "+r.Project+" "+r.Kind+" "+shortID(r.Session)), q.Search) {
		return false
	}
	return true
}

type Metric struct {
	Counts
	Estimate
	Total    int64 `json:"total"`
	Requests int   `json:"requests"`
	First    int64 `json:"first"`
	Last     int64 `json:"last"`
	Max      int64 `json:"max"`
}

func (m *Metric) include(e Event, c Estimate) {
	m.Counts.add(e.Counts)
	m.Estimate.add(c)
	m.Total += e.Sum()
	m.Requests++
	m.Max = max(m.Max, e.Sum())
	if m.First == 0 || e.At < m.First {
		m.First = e.At
	}
	m.Last = max(m.Last, e.At)
}

type Row struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	App      string `json:"app,omitempty"`
	Project  string `json:"project,omitempty"`
	Device   string `json:"device,omitempty"`
	Sessions int    `json:"sessions"`
	Metric
	set map[uint64]struct{}
}
type groups map[string]*Row

func (g groups) include(key, display string, e Event, c Estimate) *Row {
	r := g[key]
	if r == nil {
		r = &Row{Key: key, Name: display, App: e.Source, set: map[uint64]struct{}{}}
		g[key] = r
	}
	if r.App != e.Source {
		r.App = ""
	}
	r.include(e, c)
	if _, ok := r.set[e.Session]; !ok {
		r.set[e.Session] = struct{}{}
		r.Sessions++
	}
	return r
}
func (g groups) sorted(limit int) []*Row {
	rows := make([]*Row, 0, len(g))
	for _, r := range g {
		r.set = nil
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Total == rows[j].Total {
			return rows[i].Key < rows[j].Key
		}
		return rows[i].Total > rows[j].Total
	})
	if limit > 0 && len(rows) > limit {
		return rows[:limit]
	}
	return rows
}

type Point struct {
	At    int64            `json:"at"`
	Label string           `json:"label"`
	Apps  map[string]int64 `json:"apps"`
	Metric
}

func (p period) timeline() ([]Point, func(t time.Time) int) {
	start := p.start
	var points []Point
	format := "01/02"
	var index func(t time.Time) int
	switch {
	case p.hourly:
		start = time.Date(start.Year(), start.Month(), start.Day(), start.Hour(), 0, 0, 0, start.Location())
		format = "15:04"
		index = func(t time.Time) int { return int(t.Sub(start) / time.Hour) }
	case p.monthly:
		start = start.AddDate(0, 0, 1-start.Day())
		format = "2006/01"
		index = func(t time.Time) int { return (t.Year()-start.Year())*12 + int(t.Month()) - int(start.Month()) }
	default:
		first := ordinal(start)
		index = func(t time.Time) int { return ordinal(t) - first }
	}
	for current := start; current.Before(p.stop); {
		points = append(points, Point{At: current.UnixMilli(), Label: current.Format(format), Apps: make(map[string]int64)})
		switch {
		case p.hourly:
			current = current.Add(time.Hour)
		case p.monthly:
			current = current.AddDate(0, 1, 0)
		default:
			current = current.AddDate(0, 0, 1)
		}
	}
	return points, index
}

type Detail struct {
	At      int64  `json:"at"`
	App     string `json:"app"`
	Model   string `json:"model"`
	Kind    string `json:"kind"`
	Session string `json:"session"`
	Device  string `json:"device"`
	Project string `json:"project"`
	Total   int64  `json:"total"`
	Counts
	Estimate
}
type Report struct {
	Version       uint64              `json:"version"`
	Filter        Filter              `json:"filter"`
	Start         string              `json:"start"`
	End           string              `json:"end"`
	Unit          string              `json:"unit"`
	Zone          string              `json:"zone"`
	Now           int64               `json:"now"`
	Totals        Metric              `json:"totals"`
	Previous      Metric              `json:"previous"`
	Today         Metric              `json:"today"`
	Yesterday     Metric              `json:"yesterday"`
	Week          Metric              `json:"week"`
	Month         Metric              `json:"month"`
	All           Metric              `json:"all"`
	Minute        Metric              `json:"minute"`
	Apps          []*Row              `json:"apps"`
	CardApps      []*Row              `json:"cardApps"`
	Models        []*Row              `json:"models"`
	Vendors       []*Row              `json:"vendors"`
	Projects      []*Row              `json:"projects"`
	Devices       []*Row              `json:"devices"`
	Roles         []*Row              `json:"roles"`
	TopSessions   []*Row              `json:"topSessions"`
	Series        []Point             `json:"series"`
	Heat          [7][24]int64        `json:"heat"`
	BusyDays      int                 `json:"busyDays"`
	Sessions      int                 `json:"sessions"`
	Days          int                 `json:"days"`
	ActiveMinutes int                 `json:"activeMinutes"`
	P50           int64               `json:"p50"`
	P95           int64               `json:"p95"`
	Details       []Detail            `json:"details"`
	Page          int                 `json:"page"`
	Pages         int                 `json:"pages"`
	Options       map[string][]string `json:"options"`
	Duplicates    int                 `json:"duplicates"`
}
type labeledEvent struct {
	e      *Event
	device string
}

// Use one time zone (the viewing computer's) even when the other computer
// recorded the same instant on a different day in its own local time.
func (b *Book) report(q Filter, page, size int, devices map[string]string, prices PriceBook, now time.Time) (Report, error) {
	q.Search = strings.ToLower(strings.TrimSpace(q.Search))
	b.mu.RLock()
	defer b.mu.RUnlock()
	_, tz := now.Zone()
	offset := fmt.Sprintf("UTC%+03d:%02d", tz/3600, max(tz%3600, -tz%3600)/60)
	res := Report{Version: b.version.Load(), Filter: q, Unit: "day", Zone: offset, Now: now.UnixMilli(), Options: map[string][]string{}, Details: []Detail{}}
	opts := map[string]map[string]bool{"source": {}, "model": {}, "vendor": {}, "project": {}, "kind": {}}
	makers := map[string]string{}
	var seen map[uint64]bool
	if len(b.remote) > 0 && q.Device == "" {
		seen = make(map[uint64]bool, len(b.local))
	}
	oldest := now
	contextFilter := q
	contextFilter.Source = ""
	keepSourceContext := q.Source != "" && q.Session == "" && q.Model == "" && q.Vendor == ""
	if !keepSourceContext {
		contextFilter = q
	}
	items := make([]labeledEvent, 0, min(len(b.local), 80000))
	collect := func(list []Event, id string) {
		for i := range list {
			e := &list[i]
			if e.At > now.UnixMilli() {
				continue
			}
			opts["source"][e.Source] = true
			opts["model"][e.Model] = true
			if _, ok := makers[e.Model]; !ok {
				makers[e.Model] = vendor(e.Model)
				opts["vendor"][makers[e.Model]] = true
			}
			opts["kind"][e.Kind] = true
			opts["project"][choose(e.Project, unknown)] = true
			if !contextFilter.match(*e, id) {
				continue
			}
			if seen != nil {
				if seen[e.ID] {
					res.Duplicates++
					continue
				}
				seen[e.ID] = true
			}
			if (q.Source == "" || e.Source == q.Source) && e.At < oldest.UnixMilli() {
				oldest = time.UnixMilli(e.At).In(now.Location())
			}
			items = append(items, labeledEvent{e, id})
		}
	}
	collect(b.local, "local")
	ids := make([]string, 0, len(b.remote))
	for id := range b.remote {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		collect(b.remote[id], id)
	}
	for name, m := range opts {
		a := []string{}
		for opt := range m {
			a = append(a, opt)
		}
		sort.Strings(a)
		res.Options[name] = a
	}
	p, err := q.period(now, oldest)
	if err != nil {
		return res, err
	}
	res.Days = p.days
	res.Start = p.start.Format(dayFormat)
	res.End = p.stop.Add(-time.Millisecond).Format(dayFormat)
	if p.hourly {
		res.Unit = "hour"
	} else if p.monthly {
		res.Unit = "month"
	}
	points, at := p.timeline()
	apps, models, projects, machines, roles, sessions := groups{}, groups{}, groups{}, groups{}, groups{}, groups{}
	vendors := groups{}
	cardApps := groups{}
	days := map[int]struct{}{}
	minutes := map[int64]struct{}{}
	lengths := make([]int64, 0)
	rates := map[string]Rate{}
	today := dateFloor(now)
	yesterday := today.AddDate(0, 0, -1).UnixMilli()
	week := today.AddDate(0, 0, -(int(today.Weekday())+6)%7).UnixMilli()
	month := today.AddDate(0, 0, 1-today.Day()).UnixMilli()
	start, end := p.start.UnixMilli(), p.stop.UnixMilli()
	prevFrom, prevUntil := p.prevStart.UnixMilli(), p.prevStop.UnixMilli()
	selected := items[:0]
	for _, le := range items {
		e := *le.e
		rate, ok := rates[e.Model]
		if !ok {
			rate, _ = prices.lookup(e.Model)
			rates[e.Model] = rate
		}
		cost := rate.estimateAt(e.Counts, e.At)
		if keepSourceContext {
			if (q.Range == "all" || e.At >= start) && e.At < end {
				cardApps.include(e.Source, e.Source, e, cost)
			}
			if e.Source != q.Source {
				continue
			}
		}
		res.All.include(e, cost)
		if e.At >= today.UnixMilli() {
			res.Today.include(e, cost)
		} else if e.At >= yesterday {
			res.Yesterday.include(e, cost)
		}
		if e.At >= week {
			res.Week.include(e, cost)
		}
		if e.At >= month {
			res.Month.include(e, cost)
		}
		if e.At > now.UnixMilli()-60_000 {
			res.Minute.include(e, cost)
		}
		if e.At >= prevFrom && e.At < prevUntil {
			res.Previous.include(e, cost)
		}
		if e.At < start || e.At >= end {
			continue
		}
		selected = append(selected, le)
		res.Totals.include(e, cost)
		local := time.UnixMilli(e.At).In(now.Location())
		i := at(local)
		if i >= 0 && i < len(points) {
			points[i].include(e, cost)
			points[i].Apps[e.Source] += e.Sum()
		}
		res.Heat[(int(local.Weekday())+6)%7][local.Hour()] += e.Sum()
		days[ordinal(local)] = struct{}{}
		minutes[e.At/60000] = struct{}{}
		lengths = append(lengths, e.Sum())
		apps.include(e.Source, e.Source, e, cost)
		models.include(e.Model, e.Model, e, cost)
		vendors.include(makers[e.Model], makers[e.Model], e, cost)
		pr := choose(e.Project, unknown)
		projects.include(pr, pr, e, cost)
		machines.include(le.device, choose(devices[le.device], le.device), e, cost)
		roles.include(e.Kind, e.Kind, e, cost)
		key := shortID(e.Session)
		session := sessions.include(key, key[:8], e, cost)
		session.Project = pr
		session.Device = le.device
	}
	res.Series = points
	res.BusyDays = len(days)
	res.ActiveMinutes = len(minutes)
	res.Sessions = len(sessions)
	if n := len(lengths); n > 0 {
		slices.Sort(lengths)
		res.P50 = lengths[(n-1)/2]
		res.P95 = lengths[(95*n-1)/100]
	}
	res.Apps = apps.sorted(0)
	if keepSourceContext {
		res.CardApps = cardApps.sorted(0)
	} else {
		res.CardApps = res.Apps
	}
	res.Models = models.sorted(0)
	res.Vendors = vendors.sorted(0)
	res.Projects = projects.sorted(0)
	res.Devices = machines.sorted(0)
	res.Roles = roles.sorted(0)
	res.TopSessions = sessions.sorted(100)
	sort.Slice(selected, func(i, j int) bool {
		if selected[i].e.At == selected[j].e.At {
			return selected[i].e.ID > selected[j].e.ID
		}
		return selected[i].e.At > selected[j].e.At
	})
	if size <= 0 {
		size = 25
	}
	res.Pages = max(1, (len(selected)+size-1)/size)
	res.Page = min(res.Pages, max(1, page))
	lo := (res.Page - 1) * size
	for _, le := range selected[lo:min(len(selected), lo+size)] {
		e := le.e
		res.Details = append(res.Details, Detail{e.At, e.Source, e.Model, e.Kind, shortID(e.Session), le.device, choose(e.Project, unknown), e.Sum(), e.Counts, rates[e.Model].estimateAt(e.Counts, e.At)})
	}
	return res, nil
}
func positiveNumber(s string, def int) int {
	v, e := strconv.Atoi(s)
	if e != nil || v <= 0 {
		return def
	}
	return v
}
