package main

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	Codex       = "Codex"
	Claude      = "Claude Code"
	Antigravity = "Antigravity"
	Gemini      = "Gemini CLI"
	OpenCode    = "OpenCode"
	Imported    = "API"
	primary     = "主会话"
	worker      = "子代理"
	review      = "自动审核"
	checkpoint  = "上下文压缩"
	unknown     = "未标注"
	private     = "远端项目"
)

var sources = []string{Codex, Claude, Antigravity, Gemini, OpenCode, Imported}

// Counts partitions a request into disjoint buckets. Reads and writes are
// inputs. Think is the explicitly reported subset of output tokens.
type Counts struct {
	In    int64 `json:"input,omitempty"`
	Read  int64 `json:"read,omitempty"`
	Write int64 `json:"write,omitempty"`
	Long  int64 `json:"long,omitempty"`
	Out   int64 `json:"output,omitempty"`
	Think int64 `json:"think,omitempty"`
	Extra int64 `json:"extra,omitempty"`
}

func (t Counts) Input() int64  { return t.In + t.Read + t.Write + t.Long }
func (t Counts) Output() int64 { return t.Out + t.Think }
func (t Counts) Sum() int64    { return t.Input() + t.Output() + t.Extra }

func (t *Counts) add(v Counts) {
	t.In += v.In
	t.Read += v.Read
	t.Write += v.Write
	t.Long += v.Long
	t.Out += v.Out
	t.Think += v.Think
	t.Extra += v.Extra
}
func (t Counts) valid() bool {
	for _, n := range [...]int64{t.In, t.Read, t.Write, t.Long, t.Out, t.Think, t.Extra} {
		if n < 0 || n > 1_000_000_000 {
			return false
		}
	}
	return t.Sum() > 0
}

// Event is the only request-level object retained. The original transcript,
// provider identifiers and absolute paths never go into the local index.
type Event struct {
	ID      uint64 `json:"id"`
	At      int64  `json:"at"`
	Session uint64 `json:"s"`
	Source  string `json:"a"`
	Model   string `json:"m"`
	Project string `json:"p,omitempty"`
	Kind    string `json:"k"`
	Counts
}

func (r Event) valid() bool {
	if r.At < 1420070400000 || r.At > 4102444800000 || r.ID == 0 || !r.Counts.valid() {
		return false
	}
	switch r.Source {
	case Codex, Claude, Antigravity, Gemini, OpenCode, Imported:
	default:
		return false
	}
	switch r.Kind {
	case primary, worker, review, checkpoint:
	default:
		return false
	}
	return r.Model != "" && len(r.Model) <= 180 && len(r.Project) <= 256
}

func hashID(s string) uint64 {
	sum := sha256.Sum256([]byte(s))
	return binary.LittleEndian.Uint64(sum[:8])
}
func fingerprint(parts ...any) uint64 { return hashID(fmt.Sprintln(parts...)) }

func cleanLabel(v string, limit int) string {
	v = strings.TrimSpace(v)
	end := 0
	for i, ch := range v {
		if i >= limit || unicode.IsControl(ch) || ch == '\u202e' || ch == '\u202d' || ch == '\u202a' {
			break
		}
		end = i + len(string(ch))
		if end > limit {
			end = i
			break
		}
	}
	return strings.Clone(v[:end])
}
func projectName(v string) string {
	v = strings.TrimSpace(strings.ReplaceAll(v, `\`, "/"))
	if v == "" {
		return ""
	}
	b := path.Base(v)
	if b == "." || b == ".." || b == "/" || strings.HasSuffix(b, ":") {
		return ""
	}
	return cleanLabel(b, 160)
}
func unixMillis(s string) int64 {
	if s == "" {
		return 0
	}
	if v, e := strconv.ParseInt(s, 10, 64); e == nil {
		if v < 1e11 {
			return v * 1000
		}
		if v > 1e16 {
			return v / 1e6
		}
		if v > 1e14 {
			return v / 1000
		}
		return v
	}
	t, e := time.Parse(time.RFC3339Nano, s)
	if e != nil {
		return 0
	}
	return t.UnixMilli()
}
func choose(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
func valOr(v, fallback int64) int64 {
	if v == 0 {
		return fallback
	}
	return v
}
