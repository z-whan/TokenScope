package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func TestRealFilesIncremental(t *testing.T) {
	h, d := t.TempDir(), t.TempDir()
	src := filepath.Join(h, ".codex", "sessions", "2026", "12", "24")
	arc := filepath.Join(h, ".codex", "archived_sessions")
	if err := os.MkdirAll(src, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(arc, 0700); err != nil {
		t.Fatal(err)
	}
	data := `{"type":"session_meta","payload":{"id":"original","cwd":"/private/parent/project"}}
{"type":"turn_context","payload":{"model":"gpt-6.3-astra"}}
{"type":"response_item","payload":{"content":"DO_NOT_STORE_RAW_TEXT"}}
{"type":"event_msg","timestamp":"2026-12-25T15:10:11Z","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100,"cached_input_tokens":20,"output_tokens":25,"total_tokens":125},"last_token_usage":{"input_tokens":100,"cached_input_tokens":20,"output_tokens":25,"total_tokens":125}}}}
`
	appendLine := `{"type":"event_msg","timestamp":"2026-12-25T15:10:15Z","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":200,"cached_input_tokens":90,"output_tokens":50,"total_tokens":250}}}}`
	file := filepath.Join(src, "rollout-a.jsonl")
	write := func(name string, raw []byte) {
		t.Helper()
		if err := os.WriteFile(name, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	more := func(raw string) {
		t.Helper()
		f, e := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0600)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = f.WriteString(raw); e != nil {
			t.Fatal(e)
		}
		f.Close()
	}
	write(file, []byte(data))
	z, e := zstd.NewWriter(nil)
	if e != nil {
		t.Fatal(e)
	}
	write(filepath.Join(arc, "rollout-dup.jsonl.zst"), z.EncodeAll([]byte(data), nil))
	write(filepath.Join(arc, "rollout-other.jsonl.zst"), z.EncodeAll([]byte(strings.ReplaceAll(data, "original", "other")), nil))
	z.Close()
	b := emptyBook(d)
	s := newScanner(h, d, true, b)
	run := func(full bool) ScanInfo {
		t.Helper()
		v, e := s.scan(context.Background(), full)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	if v := run(true); v.Updated != 2 || v.Sources[0].Compressed != 2 {
		t.Fatalf("archive dedup %+v", v)
	}
	seen := b.version.Load()
	if v := run(true); v.Updated != 0 || v.Read != 0 || b.version.Load() != seen {
		t.Fatal("unmodified files were reread")
	}
	more(appendLine[:60])
	if v := run(false); v.Updated != 0 {
		t.Fatal("premature partial record")
	}
	more(appendLine[60:] + "\n")
	if v := run(false); v.Updated != 1 || v.Read != int64(len(appendLine)+1) || len(b.local) != 3 {
		t.Fatal(v, len(b.local))
	}
	r := b.local[2]
	if r.In != 30 || r.Read != 70 || r.Out != 25 || r.Model != "gpt-6.3-astra" || r.Project != "project" {
		t.Fatal(r)
	}
	raw, e := os.ReadFile(filepath.Join(d, indexName))
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(raw, []byte("DO_NOT_STORE_RAW_TEXT")) || bytes.Contains(raw, []byte("/private/parent")) {
		t.Fatal("content persisted")
	}
	write(filepath.Join(d, indexName), append(raw, []byte{4, 0, 0, 0, 5, 0, 0, 0, 1, 2}...))
	b = emptyBook(d)
	if err := b.restore(); err != nil {
		t.Fatal(err)
	}
	s = newScanner(h, d, true, b)
	if v := run(true); v.Read != 0 || len(b.local) != 3 {
		t.Fatal("restart replay", v)
	}
	more(appendLine + "\n")
	if v := run(false); v.Updated != 0 || len(b.local) != 3 {
		t.Fatal("repeat after restart")
	}
	write(file, []byte(strings.ReplaceAll(data, "original", "replacement")))
	if v := run(false); v.Updated != 1 || len(b.local) != 4 {
		t.Fatal("rotation")
	}
	if e := b.compact(true); e != nil {
		t.Fatal(e)
	}
	restored := emptyBook(d)
	if err := restored.restore(); err != nil || len(restored.local) != 4 {
		t.Fatal(err)
	}
}

func TestLocalAPIBoundaries(t *testing.T) {
	dir := t.TempDir()
	cfg, e := newConfig(dir)
	if e != nil {
		t.Fatal(e)
	}
	b := emptyBook(dir)
	a := &App{cfg: cfg, b: b, scanner: newScanner(dir, dir, true, b), dir: dir, instance: Instance{"127.0.0.1:48321", secret(24), 123}, mesh: newMesh(cfg, b), headless: true}
	a.notice("")
	h := a.routes()
	run := func(method, path, host, origin, key, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(body))
		req.Header.Set("X-TokenScope", key)
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	host, key := a.instance.Address, a.instance.Secret
	for _, path := range []string{"/api/status", "/api/report", "/api/prices", "/api/diagnostics"} {
		if w := run("GET", path, host, "", "none", ""); w.Code != 401 {
			t.Fatal("missing key", path, w.Code)
		}
		if w := run("GET", path, host, "https://elsewhere.invalid", key, ""); w.Code != 403 {
			t.Fatal("wrong origin", path, w.Code)
		}
		if w := run("GET", path, "attacker.invalid", "", key, ""); w.Code != 403 {
			t.Fatal("host mismatch", path, w.Code)
		}
		w := run("GET", path, host, "", key, "")
		if w.Code != 200 || strings.Contains(w.Body.String(), key) || strings.Contains(w.Body.String(), cfg.get().Salt) {
			t.Error(path, w.Code)
		}
	}
	if w := run("GET", "/", host, "", "", ""); w.Code != 200 || w.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("missing UI")
	}
	for _, path := range []string{"/settings.json", "/../settings.json", "/api/rebuild", "/api/exit", "/v1/usage"} {
		if w := run("GET", path, host, "", key, ""); w.Code < 400 {
			t.Fatal(path)
		}
	}
	if w := run("POST", "/api/folder", host, "", key, `{"folder":"../../"}`); w.Code != 400 {
		t.Fatal("arbitrary directory")
	}
	if w := run("POST", "/api/live", host, "", key, `{"live":false}`); w.Code != 200 || cfg.get().Live {
		t.Fatal("pause")
	}
	if w := run(http.MethodPost, "/api/refresh", host, "", key, "{}"); w.Code != 200 {
		t.Fatal(w.Code)
	}
}
