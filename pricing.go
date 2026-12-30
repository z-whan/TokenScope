package main

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

const priceDate = "2026-12-30"
const deepSeekURL = "https://api-docs.deepseek.com/quick_start/pricing/"
const openAIURL = "https://developers.openai.com/api/docs/pricing"
const claudeURL = "https://platform.claude.com/docs/en/about-claude/pricing"
const googleURL = "https://aistudio.google.com/docs/pricing"

type Rate struct {
	Model     string  `json:"model"`
	In        float64 `json:"input"`
	Read      float64 `json:"read"`
	Write     float64 `json:"write"`
	Long      float64 `json:"long"`
	Out       float64 `json:"output"`
	Threshold int64   `json:"threshold,omitempty"`
	FactorIn  float64 `json:"factorIn,omitempty"`
	FactorOut float64 `json:"factorOut,omitempty"`
	Link      string  `json:"link,omitempty"`
	Manual    bool    `json:"manual,omitempty"`
}
type PriceBook map[string]Rate

func published() PriceBook {
	p := PriceBook{}
	add := func(link, models string, in, read, write, long, out float64, threshold int64, upIn, upOut float64) {
		for _, model := range strings.Fields(models) {
			p[model] = Rate{model, in, read, write, long, out, threshold, upIn, upOut, link, false}
		}
	}
	// USD per million text tokens at standard rates. Apply the context
	// threshold to each event before grouping or comparing time periods.
	add(openAIURL, "gpt-6.3-astra gpt-6.2-astra", 8, .4, 10, 20, 40, 272000, 2, 1.5)
	add(openAIURL, "gpt-6.2-sol gpt-6.1-sol", 2, .1, 2.5, 5, 10, 272000, 2, 1.5)
	add(openAIURL, "gpt-6.1-terra", 1, .05, 1.25, 2.5, 5, 272000, 2, 1.5)
	add(openAIURL, "gpt-6-luna", .1, .01, .125, .25, .5, 272000, 2, 1.5)
	add(openAIURL, "gpt-6-astra", 10, 1, 12.5, 25, 50, 272000, 2, 1.5)
	add(openAIURL, "gpt-6-sol", 2, .2, 2.5, 5, 10, 272000, 2, 1.5)
	add(openAIURL, "gpt-5.6-sol", 5, .5, 6.25, 12.5, 30, 272000, 2, 1.5)
	add(openAIURL, "gpt-5.5", 5, .5, 5, 5, 30, 272000, 2, 1.5)
	add(openAIURL, "gpt-5.4", 2.5, .25, 2.5, 2.5, 15, 272000, 2, 1.5)
	add(openAIURL, "gpt-5.4-mini", .75, .075, .75, .75, 4.5, 0, 0, 0)
	add(openAIURL, "gpt-5.4-nano", .2, .02, .2, .2, 1.25, 0, 0, 0)
	add(openAIURL, "gpt-5.3-codex gpt-5.2-codex gpt-5.2", 1.75, .175, 1.75, 1.75, 14, 0, 0, 0)
	add(openAIURL, "gpt-5.1-codex gpt-5.1-codex-max gpt-5-codex gpt-5 gpt-5.1", 1.25, .125, 1.25, 1.25, 10, 0, 0, 0)
	add(openAIURL, "gpt-5-mini", .25, .025, .25, .25, 2, 0, 0, 0)
	add(claudeURL, "claude-fable-5-2 claude-mythos-5-2", 8, .2, 10, 16, 40, 0, 0, 0)
	add(claudeURL, "claude-opus-5-6 claude-opus-5-5", 4, .2, 5, 8, 20, 0, 0, 0)
	add(claudeURL, "claude-opus-5 claude-opus-4-8 claude-opus-4-7 claude-opus-4-6 claude-opus-4-5", 5, .5, 6.25, 10, 25, 0, 0, 0)
	add(claudeURL, "claude-opus-4-1 claude-opus-4", 15, 1.5, 18.75, 30, 75, 0, 0, 0)
	add(claudeURL, "claude-sonnet-5-6 claude-sonnet-5-5", 2, .1, 2.5, 4, 10, 0, 0, 0)
	add(claudeURL, "claude-sonnet-5", 2, .2, 2.5, 4, 10, 0, 0, 0)
	add(claudeURL, "claude-sonnet-4-6 claude-sonnet-4-5 claude-sonnet-4", 3, .3, 3.75, 6, 15, 0, 0, 0)
	add(claudeURL, "claude-haiku-4-5", 1, .1, 1.25, 2, 5, 0, 0, 0)
	add(claudeURL, "claude-haiku-5-5", .1, .01, .125, .2, .5, 100000, 5, 5)
	add(googleURL, "gemini-4-neon", 3, .15, 3, 3, 15, 0, 0, 0)
	add(googleURL, "gemini-4-hydrogen", 1.5, .075, 1.5, 1.5, 7.5, 0, 0, 0)
	add(googleURL, "gemini-4-carbon", 4, .2, 4, 4, 20, 0, 0, 0)
	add(deepSeekURL, "deepseek-flash deepseek-v4-flash deepseek-v4-flash-vision-exp deepseek-v4.1-flash deepseek-v4.1-flash-1214 deepseek-v4.1-flash-free deepseek-v4.1-flash-1214-free deepseek-v4-flash-free", .15, .003, .15, .15, .60, 0, 0, 0)
	add(deepSeekURL, "deepseek-v4-pro deepseek-v4-pro-0813", .66, .022, .66, .66, 1.98, 0, 0, 0)
	return p
}

func (r Rate) allowed() bool {
	if r.Model == "" || r.Model != cleanLabel(r.Model, 160) {
		return false
	}
	for _, v := range []float64{r.In, r.Out, r.Read, r.Write, r.Long} {
		if math.IsInf(v, 0) || math.IsNaN(v) || v < 0 || v > 1e6 {
			return false
		}
	}
	return true
}
func withOverrides(overrides map[string]Rate) PriceBook {
	p := published()
	for _, v := range overrides {
		if v.allowed() {
			p[strings.ToLower(v.Model)] = Rate{Model: v.Model, In: v.In, Read: v.Read, Write: v.Write, Long: v.Long, Out: v.Out, Manual: true}
		}
	}
	return p
}

var dateSuffix = regexp.MustCompile(`-(?:20\d\d-\d\d-\d\d|20\d{6})$`)
var effortSuffix = regexp.MustCompile(`-(?:tiered-)?(?:low|medium|high|xhigh|extra|thinking)$`)

func (p PriceBook) lookup(name string) (Rate, bool) {
	m := strings.ToLower(name)
	if r, ok := p[m]; ok {
		return r, true
	}
	if i := strings.LastIndexByte(m, '/'); i >= 0 {
		m = m[i+1:]
	}
	m = dateSuffix.ReplaceAllString(m, "")
	if strings.HasPrefix(m, "gemini-") {
		m = effortSuffix.ReplaceAllString(m, "")
	}
	if strings.HasPrefix(m, "claude-") {
		m = strings.ReplaceAll(m, ".", "-")
	}
	r, ok := p[m]
	return r, ok
}
func (p PriceBook) list() []Rate {
	rows := make([]Rate, 0, len(p))
	for _, r := range p {
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Model < rows[j].Model })
	return rows
}

type Estimate struct {
	USD         float64 `json:"usd"`
	Priced      int64   `json:"priced"`
	Saved       float64 `json:"saved"`
	InputUSD    float64 `json:"inputUSD"`
	ReadUSD     float64 `json:"readUSD"`
	WriteUSD    float64 `json:"writeUSD"`
	OutputUSD   float64 `json:"outputUSD"`
	LongContext int     `json:"longContext"`
}

func (e *Estimate) add(b Estimate) {
	e.USD += b.USD
	e.Priced += b.Priced
	e.Saved += b.Saved
	e.InputUSD += b.InputUSD
	e.ReadUSD += b.ReadUSD
	e.WriteUSD += b.WriteUSD
	e.OutputUSD += b.OutputUSD
	e.LongContext += b.LongContext
}

// The two peak windows are defined in UTC. Both fall on the same date
// in China. Chinese holidays and weekends are always off-peak.
func deepSeekPeak(at int64) bool {
	t := time.UnixMilli(at).UTC()
	h := t.Hour()
	if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday || !((h >= 1 && h < 4) || (h >= 6 && h < 10)) {
		return false
	}
	d := int(t.Month())*100 + t.Day()
	switch t.Year() {
	case 2026:
		return !(d <= 103 || d >= 215 && d <= 223 || d >= 404 && d <= 406 || d >= 501 && d <= 505 || d >= 619 && d <= 621 || d >= 925 && d <= 927 || d >= 1001 && d <= 1007)
	case 2027:
		return !(d <= 103 || d >= 205 && d <= 213 || d >= 403 && d <= 405 || d >= 501 && d <= 505 || d == 609 || d == 915 || d >= 1001 && d <= 1007)
	}
	return true
}
func (r Rate) estimateAt(t Counts, at int64) Estimate {
	if !r.Manual && r.Link == deepSeekURL && deepSeekPeak(at) {
		r.In *= 2
		r.Read *= 2
		r.Write *= 2
		r.Long *= 2
		r.Out *= 2
	}
	return r.estimate(t)
}
func (r Rate) estimate(t Counts) Estimate {
	if r.Model == "" {
		return Estimate{}
	}
	a, b := 1e-6, 1e-6
	long := 0
	if r.Threshold > 0 && t.Input() > r.Threshold {
		a *= r.FactorIn
		b *= r.FactorOut
		long = 1
	}
	e := Estimate{Priced: t.Sum() - t.Extra, LongContext: long,
		InputUSD: float64(t.In) * r.In * a, ReadUSD: float64(t.Read) * r.Read * a,
		WriteUSD: (float64(t.Write)*r.Write + float64(t.Long)*r.Long) * a, OutputUSD: float64(t.Output()) * r.Out * b}
	e.USD = e.InputUSD + e.ReadUSD + e.WriteUSD + e.OutputUSD
	e.Saved = float64(t.Read) * (r.In - r.Read) * a
	return e
}
