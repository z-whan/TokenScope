package main

import (
	"context"
	"strings"
	"testing"
)

func parsed(s *FileState, lines ...string) []Event {
	var out []Event
	for _, v := range lines {
		s.parse([]byte(v), func(e Event) { out = append(out, e) })
	}
	return out
}
func TestUsageParserCodex(t *testing.T) {
	s := initial(Codex, "rollout-a.jsonl")
	lines := []string{
		`{"type":"session_meta","payload":{"id":"abc","cwd":"C:\\work\\paint","parent_thread_id":"parent","subagent_history_start_ordinal":5}}`,
		`{"timestamp":"2026-12-26T15:00:00Z","ordinal":2,"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":10,"output_tokens":10,"total_tokens":20}}}}`,
		`{"type":"turn_context","payload":{"model":"gpt-6.3-astra"}}`,
		`{"timestamp":"2026-12-26T15:01:00Z","ordinal":5,"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":21000,"output_tokens":120,"total_tokens":21120},"last_token_usage":{"input_tokens":1000,"cached_input_tokens":800,"cache_write_input_tokens":100,"output_tokens":120,"reasoning_output_tokens":80,"total_tokens":1120}}}}`,
		`{"timestamp":"2026-12-26T15:02:00Z","ordinal":6,"type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"window_minutes":300,"used_percent":67,"resets_at":2012308135}},"info":{"total_token_usage":{"input_tokens":21000,"output_tokens":120,"total_tokens":21120}}}}`,
		`{"timestamp":"2026-12-26T15:03:00Z","ordinal":7,"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":22000,"cached_input_tokens":800,"output_tokens":320,"total_tokens":22320}}}}`,
		`{"timestamp":"2026-12-26T15:04:00Z","ordinal":8,"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}}}`,
		`{"timestamp":"2026-12-26T15:05:00Z","ordinal":9,"type":"event_msg","payload":{"type":"token_count","info":null}}`,
	}
	got := parsed(&s, lines...)
	if len(got) != 3 {
		t.Fatalf("%d: %+v", len(got), s)
	}
	if got[0].Counts != (Counts{In: 100, Read: 800, Write: 100, Out: 40, Think: 80}) || got[0].Kind != worker || got[0].Project != "paint" || got[0].Model != "gpt-6.3-astra" || got[0].Sum() != 1120 {
		t.Errorf("%+v", got[0])
	}
	if got[1].Sum() != 1200 || got[2].Sum() != 15 || s.Limits[0].Used != 67 || s.Repeats != 2 {
		t.Errorf("%+v %+v", s, got)
	}
}
func TestClaudeBlockDedupe(t *testing.T) {
	const row = `{"timestamp":"2026-12-27T11:11:11.101Z","sessionId":"s1","requestId":"rq1","type":"assistant","message":{"id":"msg1","model":"claude-opus-5-6","usage":{"input_tokens":20,"output_tokens":70,"cache_read_input_tokens":1000,"cache_creation_input_tokens":180,"cache_creation":{"ephemeral_5m_input_tokens":80,"ephemeral_1h_input_tokens":100},"output_tokens_details":{"thinking_tokens":40}}}}`
	s := initial(Claude, "file.jsonl")
	entries := parsed(&s, row, row, strings.Replace(row, "s1", "s2", 1), strings.Replace(row, "msg1", "msg2", 1), strings.Replace(row, "claude-opus-5-6", "<synthetic>", 1))
	b := emptyBook(t.TempDir())
	if n := b.merge(Frame{Rows: entries}); n != 2 {
		t.Fatal(n)
	}
	r := b.local[0]
	if r.Counts != (Counts{In: 20, Out: 30, Think: 40, Write: 80, Long: 100, Read: 1000}) || r.Sum() != 1270 {
		t.Fatal(r)
	}
	r.Out += 20
	b.merge(Frame{Rows: []Event{r}})
	if b.local[0].Sum() != 1290 || len(b.local) != 2 {
		t.Fatal("late usage update")
	}
}

func TestAlternativeClients(t *testing.T) {
	cases := []struct {
		src, json string
		want      Counts
	}{
		{Gemini, `{"sessionId":"abc","messages":[{"id":"z","model":"gemini-4-neon","timestamp":"2026-12-20T00:00:00Z","type":"gemini","tokens":{"input":100,"cached":70,"output":20,"thoughts":5,"total":125}}]}`, Counts{In: 30, Read: 70, Out: 20, Think: 5}},
		{Antigravity, `{"created_at":"2026-12-20T00:00:00Z","type":"PLANNER_RESPONSE","model":"gemini-4-neon-medium","step_index":1,"input_tokens":30,"cache_read_tokens":70,"output_tokens":25}`, Counts{In: 30, Read: 70, Out: 25}},
		{OpenCode, `{"role":"assistant","id":"message","modelID":"test","time":{"created":1796173720400},"tokens":{"input":30,"cache":{"read":70,"write":22},"output":22,"reasoning":3}}`, Counts{In: 30, Read: 70, Write: 22, Out: 22, Think: 3}},
		{Imported, `{"timestamp":1796173720,"model":"gpt-5.5","usage":{"prompt_tokens":100,"prompt_tokens_details":{"cached_tokens":70},"completion_tokens":25,"completion_tokens_details":{"reasoning_tokens":5}}}`, Counts{In: 30, Read: 70, Out: 20, Think: 5}},
		{Imported, `{"created_at":1796173720,"model":"custom","usage":{"input_tokens":40,"cache_read_input_tokens":50,"cache_creation_input_tokens":20,"output_tokens":10}}`, Counts{In: 40, Read: 50, Write: 20, Out: 10}},
	}
	for _, c := range cases {
		s := initial(c.src, "one")
		e := parsed(&s, c.json)
		if len(e) != 1 || e[0].Counts != c.want {
			t.Errorf("%s: %+v", c.src, e)
		}
	}
	a := initial(Antigravity, "id/.system_generated/logs/transcript.jsonl")
	b := initial(Antigravity, "id/.system_generated/logs/chunks/transcript_full/00000000.jsonl")
	if a.Session != b.Session {
		t.Fatal("chunk id")
	}
	got := parsed(&b, strings.Replace(cases[1].json, "PLANNER_RESPONSE", "CHECKPOINT", 1))
	if len(got) != 1 || got[0].Kind != checkpoint {
		t.Fatal(got)
	}
}

func TestParsingPartialAndLargeRows(t *testing.T) {
	s := initial(Imported, "one")
	text := "\xef\xbb\xbf" + `{"timestamp":1796173720,"input_tokens":100}` + "\r\n{bad}\n" + `{"timestamp":1796173721,"input_tokens":200}`
	n := 0
	emit := func(_ Event) { n++ }
	if err := readLines(context.Background(), strings.NewReader(text+`
{"timestamp":`), &s, emit); err != nil {
		t.Fatal(err)
	}
	if n != 2 || s.Errors != 1 || s.Offset != int64(len(text)+1) {
		t.Fatal(s, n)
	}
	s = initial(Codex, "one")
	large := `{"type":"response_item","payload":"` + strings.Repeat("a", 250000) + `"}` + "\n"
	if err := readLines(context.Background(), strings.NewReader(large), &s, emit); err != nil || s.Offset != int64(len(large)) || s.Errors != 0 {
		t.Fatal(s, err)
	}
}
