package main

import (
	"bytes"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
)

// State travels with the file cursor so live scans need not re-read context.
type FileState struct {
	Size, MTime, Offset          int64
	Guard                        uint64
	Source, Model, Project, Kind string
	Session, Parent              uint64
	Last                         counters
	Epoch                        uint64
	StartOrdinal                 int64
	Fork                         bool
	Limits                       [2]Limit
	Errors, Repeats              int
}
type Limit struct {
	At      int64   `json:"at"`
	Minutes int64   `json:"minutes"`
	Used    float64 `json:"used"`
	Reset   int64   `json:"reset"`
}

type counters struct{ Input, Cached, Written, Output, Thinking, Total int64 }

func countFields(u gjson.Result) counters {
	v := counters{u.Get("input_tokens").Int(), u.Get("cached_input_tokens").Int(),
		u.Get("cache_write_input_tokens").Int(), u.Get("output_tokens").Int(),
		u.Get("reasoning_output_tokens").Int(), u.Get("total_tokens").Int()}
	v.Total = valOr(v.Total, v.Input+v.Output)
	return v
}
func (a counters) minus(b counters) counters {
	return counters{a.Input - b.Input, a.Cached - b.Cached, a.Written - b.Written,
		a.Output - b.Output, a.Thinking - b.Thinking, a.Total - b.Total}
}
func (a counters) counts() Counts {
	read := min(a.Input, a.Cached)
	write := min(a.Input-read, a.Written)
	thought := min(a.Thinking, a.Output)
	return Counts{In: a.Input - read - write, Read: read, Write: write,
		Out: a.Output - thought, Think: thought, Extra: max(0, a.Total-a.Input-a.Output)}
}
func (s *FileState) newEvent(at int64) Event {
	return Event{Source: s.Source, Model: choose(s.Model, unknown), Project: s.Project, Kind: choose(s.Kind, primary), At: at, Session: s.Session}
}
func (s *FileState) captureQuota(p gjson.Result, at int64) {
	limits := p.Get("rate_limits")
	if !limits.IsObject() {
		return
	}
	id := limits.Get("limit_id").String()
	if id != "" && id != "codex" {
		return
	}
	for i, k := range []string{"primary", "secondary"} {
		x := limits.Get(k)
		if x.Get("used_percent").Exists() && x.Get("window_minutes").Int() > 0 && at >= s.Limits[i].At {
			s.Limits[i] = Limit{at, x.Get("window_minutes").Int(), x.Get("used_percent").Float(), x.Get("resets_at").Int() * 1000}
		}
	}
}

// Token records are often followed by one or more quota-only snapshots.
// Prefer last_token_usage to avoid billing an inherited conversation again.
func (s *FileState) codex(o gjson.Result) (Event, bool) {
	p := o.Get("payload")
	switch o.Get("type").String() {
	case "session_meta":
		if id := choose(p.Get("id").String(), p.Get("session_id").String()); id != "" {
			s.Session = hashID(id)
		}
		if base := projectName(p.Get("cwd").String()); base != "" {
			s.Project = base
		}
		if m := p.Get("model").String(); m != "" {
			s.Model = cleanLabel(m, 160)
		}
		if id := p.Get("parent_thread_id").String(); id != "" {
			s.Parent = hashID(id)
			s.Kind = worker
		}
		if p.Get("source.subagent").Exists() {
			s.Kind = worker
		}
		s.StartOrdinal = p.Get("subagent_history_start_ordinal").Int()
		s.Fork = p.Get("history_base").IsObject() || p.Get("forked_from_id").String() != ""
		return Event{}, false
	case "turn_context":
		if model := choose(p.Get("model").String(), p.Get("collaboration_mode.settings.model").String()); model != "" {
			s.Model = cleanLabel(model, 160)
		}
		if base := projectName(p.Get("cwd").String()); base != "" {
			s.Project = base
		}
		return Event{}, false
	case "event_msg":
		if p.Get("type").String() != "token_count" {
			return Event{}, false
		}
	default:
		return Event{}, false
	}
	if ord := o.Get("ordinal"); ord.Exists() && ord.Int() < s.StartOrdinal {
		s.Repeats++
		return Event{}, false
	}
	at := unixMillis(o.Get("timestamp").String())
	s.captureQuota(p, at)
	info := p.Get("info")
	if !info.IsObject() {
		return Event{}, false
	}
	cum := countFields(info.Get("total_token_usage"))
	last := countFields(info.Get("last_token_usage"))
	if cum.Total > 0 {
		if cum.Total == s.Last.Total {
			s.Repeats++
			return Event{}, false
		}
		if cum.Total < s.Last.Total {
			s.Last = counters{}
			s.Epoch++
		}
		if last.Total == 0 {
			if s.Fork && s.Last.Total == 0 {
				s.Last = cum
				s.Repeats++
				return Event{}, false
			}
			last = cum.minus(s.Last)
		} else if last.Input == 0 && last.Output == 0 && s.Fork && s.Last.Total == 0 && cum.Total > last.Total {
			// A context-compaction marker only describes the size of the
			// inherited window. There was no model input/output in this row.
			s.Last = cum
			s.Repeats++
			return Event{}, false
		}
		s.Last = cum
	}
	if last.Total <= 0 {
		return Event{}, false
	}
	e := s.newEvent(at)
	if m := choose(info.Get("model").String(), p.Get("model").String()); m != "" {
		e.Model = cleanLabel(m, 160)
	}
	if e.Model == "codex-auto-review" {
		e.Kind = review
	}
	if inc := info.Get("last_usage_includes_reasoning"); inc.Exists() && !inc.Bool() && last.Total >= last.Input+last.Output+last.Thinking {
		last.Output += last.Thinking
	}
	e.Counts = last.counts()
	switch {
	case cum.Total <= 0:
		e.ID = fingerprint(Codex, e.Session, at, last)
	case e.Kind == review && s.Parent != 0:
		// The auto-review stream can rotate between multiple child files.
		// Its first line can replay exactly the previous response.
		e.ID = fingerprint("review", s.Parent, s.Epoch, cum, last)
	default:
		e.ID = fingerprint(Codex, e.Session, s.Epoch, cum.Total, at)
	}
	return e, true
}

func anthropicCounts(u gjson.Result) Counts {
	created := u.Get("cache_creation_input_tokens").Int()
	long := u.Get("cache_creation.ephemeral_1h_input_tokens").Int()
	created = max(created, long+u.Get("cache_creation.ephemeral_5m_input_tokens").Int())
	out := u.Get("output_tokens").Int()
	think := min(out, u.Get("output_tokens_details.thinking_tokens").Int())
	return Counts{In: u.Get("input_tokens").Int(), Read: u.Get("cache_read_input_tokens").Int(), Write: created - long, Long: long, Out: out - think, Think: think}
}
func (s *FileState) claude(o gjson.Result) (Event, bool) {
	if o.Get("type").String() != "assistant" {
		return Event{}, false
	}
	m := o.Get("message")
	u := m.Get("usage")
	if !u.IsObject() || m.Get("model").String() == "<synthetic>" {
		return Event{}, false
	}
	e := s.newEvent(unixMillis(o.Get("timestamp").String()))
	if id := o.Get("sessionId").String(); id != "" {
		e.Session = hashID(id)
	}
	if o.Get("isSidechain").Bool() || o.Get("agentId").String() != "" {
		e.Kind = worker
	}
	e.Model = cleanLabel(choose(m.Get("model").String(), o.Get("requestedModel").String(), unknown), 160)
	e.Project = projectName(o.Get("cwd").String())
	e.Counts = anthropicCounts(u)
	// A request can generate several blocks, and a fork can copy those
	// blocks into another file. An API message ID is stable across both.
	id := choose(m.Get("id").String(), o.Get("requestId").String(), o.Get("uuid").String())
	if id != "" {
		e.ID = fingerprint(Claude, id)
	} else {
		e.ID = fingerprint(Claude, e.Session, e.At, e.Counts)
	}
	return e, e.Sum() > 0
}
func (s *FileState) antigravity(o gjson.Result) (Event, bool) {
	kind := o.Get("type").String()
	if kind != "PLANNER_RESPONSE" && kind != "CHECKPOINT" {
		return Event{}, false
	}
	if !o.Get("input_tokens").Exists() && !o.Get("output_tokens").Exists() {
		return Event{}, false
	}
	e := s.newEvent(unixMillis(o.Get("created_at").String()))
	if kind == "CHECKPOINT" {
		e.Kind = checkpoint
	}
	e.Model = cleanLabel(choose(o.Get("model").String(), unknown), 160)
	// Antigravity logs separate fresh input and cached reads.
	e.Counts = Counts{In: o.Get("input_tokens").Int(), Read: o.Get("cache_read_tokens").Int(), Write: o.Get("cache_write_tokens").Int(), Out: o.Get("output_tokens").Int()}
	e.ID = fingerprint(Antigravity, e.Session, o.Get("step_index").String(), kind, e.At)
	return e, e.Sum() > 0
}
func (s *FileState) gemini(o gjson.Result) (Event, bool) {
	if o.Get("type").String() != "gemini" {
		return Event{}, false
	}
	tokens := o.Get("tokens")
	if !tokens.IsObject() {
		return Event{}, false
	}
	e := s.newEvent(unixMillis(o.Get("timestamp").String()))
	e.Model = cleanLabel(choose(o.Get("model").String(), unknown), 160)
	t := tokens.Get("input").Int()
	read := min(t, tokens.Get("cached").Int())
	e.Counts = Counts{In: t - read, Read: read, Out: tokens.Get("output").Int(), Think: tokens.Get("thoughts").Int()}
	e.Extra = max(0, tokens.Get("total").Int()-e.Sum())
	if id := o.Get("id").String(); id != "" {
		e.ID = fingerprint(Gemini, id)
	} else {
		e.ID = fingerprint(Gemini, e.Session, e.At, e.Counts)
	}
	return e, e.Sum() > 0
}
func (s *FileState) opencode(o gjson.Result) (Event, bool) {
	if o.Get("role").String() != "assistant" || !o.Get("tokens").IsObject() {
		return Event{}, false
	}
	t := o.Get("tokens")
	e := s.newEvent(unixMillis(choose(o.Get("time.completed").String(), o.Get("time.created").String())))
	if id := o.Get("sessionID").String(); id != "" {
		e.Session = hashID(id)
	}
	e.Model = cleanLabel(choose(o.Get("modelID").String(), unknown), 160)
	e.Project = projectName(o.Get("path.cwd").String())
	e.Counts = Counts{In: t.Get("input").Int(), Read: t.Get("cache.read").Int(), Write: t.Get("cache.write").Int(), Out: t.Get("output").Int(), Think: t.Get("reasoning").Int()}
	if id := o.Get("id").String(); id != "" {
		e.ID = fingerprint(OpenCode, id)
	} else {
		e.ID = fingerprint(OpenCode, e.Session, e.At, e.Counts)
	}
	return e, e.Sum() > 0
}

// A narrow, documented JSONL bridge for gateway exports and other clients.
// No chat history, secrets, or arbitrary endpoints are accepted by the UI.
func (s *FileState) custom(o gjson.Result) (Event, bool) {
	e := s.newEvent(unixMillis(choose(o.Get("timestamp").String(), o.Get("created").String(), o.Get("created_at").String())))
	e.Model = cleanLabel(choose(o.Get("model").String(), unknown), 160)
	if id := o.Get("session_id").String(); id != "" {
		e.Session = hashID(id)
	}
	e.Project = projectName(o.Get("project").String())
	u := o.Get("usage")
	if !u.IsObject() {
		u = o
	}
	if u.Get("cache_read_input_tokens").Exists() || u.Get("cache_creation_input_tokens").Exists() {
		e.Counts = anthropicCounts(u)
	} else {
		a := countFields(u)
		a.Input = valOr(a.Input, u.Get("prompt_tokens").Int())
		a.Output = valOr(a.Output, u.Get("completion_tokens").Int())
		a.Cached = max(a.Cached, u.Get("input_tokens_details.cached_tokens").Int(), u.Get("prompt_tokens_details.cached_tokens").Int(), u.Get("prompt_cache_hit_tokens").Int())
		a.Input = valOr(a.Input, a.Cached+u.Get("prompt_cache_miss_tokens").Int())
		a.Thinking = max(a.Thinking, u.Get("output_tokens_details.reasoning_tokens").Int(), u.Get("completion_tokens_details.reasoning_tokens").Int())
		e.Counts = a.counts()
	}
	if id := choose(o.Get("id").String(), o.Get("request_id").String()); id != "" {
		e.ID = fingerprint(Imported, id)
	} else {
		e.ID = fingerprint(Imported, e.Model, e.At, e.Counts)
	}
	return e, e.Sum() > 0
}

func initial(src, file string) FileState {
	base := filepath.Base(file)
	base = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(base, ".zst"), ".jsonl"), ".json")
	state := FileState{Source: src, Session: hashID(base)}
	if src == Antigravity {
		parts := strings.Split(filepath.ToSlash(file), "/")
		for i, p := range parts {
			if p == ".system_generated" && i > 0 {
				state.Session = hashID(parts[i-1])
				break
			}
		}
	}
	if src == Claude && strings.Contains(filepath.ToSlash(file), "/subagents/") {
		state.Kind = worker
	}
	return state
}

func (s *FileState) parse(line []byte, emit func(Event)) {
	line = bytes.TrimSpace(line)
	line = bytes.TrimPrefix(line, []byte("\xef\xbb\xbf"))
	if len(line) == 0 {
		return
	}
	// Filter oversized unrelated image/tool messages before any JSON decoding.
	head := line[:min(512, len(line))]
	switch s.Source {
	case Codex:
		if !bytes.Contains(head, []byte(`"token_count"`)) && !bytes.Contains(head, []byte(`"session_meta"`)) && !bytes.Contains(head, []byte(`"turn_context"`)) {
			return
		}
	case Claude:
		if !bytes.Contains(line, []byte(`"usage"`)) || !bytes.Contains(line, []byte(`"assistant"`)) {
			return
		}
	case Antigravity:
		if !bytes.Contains(head, []byte(`"PLANNER_RESPONSE"`)) && !bytes.Contains(head, []byte(`"CHECKPOINT"`)) {
			return
		}
	}
	if !gjson.ValidBytes(line) {
		s.Errors++
		return
	}
	o := gjson.ParseBytes(line)
	add := func(e Event, ok bool) {
		if !ok {
			return
		}
		if e.valid() {
			emit(e)
		} else {
			s.Errors++
		}
	}
	switch s.Source {
	case Codex:
		add(s.codex(o))
	case Claude:
		add(s.claude(o))
	case Antigravity:
		add(s.antigravity(o))
	case Gemini:
		if id := o.Get("sessionId").String(); id != "" {
			s.Session = hashID(id)
		}
		if ms := o.Get("messages"); ms.IsArray() {
			ms.ForEach(func(_, v gjson.Result) bool { add(s.gemini(v)); return true })
		} else {
			add(s.gemini(o))
		}
	case OpenCode:
		add(s.opencode(o))
	case Imported:
		add(s.custom(o))
	}
}

func shortID(n uint64) string {
	id := strconv.FormatUint(n, 16)
	return strings.Repeat("0", max(0, 16-len(id))) + id
}
