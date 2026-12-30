package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/tidwall/gjson"
)

type fileSpec struct {
	path, src   string
	id          uint64
	size, mtime int64
}
type SourceStatus struct {
	Databases  int    `json:"databases,omitempty"`
	Source     string `json:"source"`
	Files      int    `json:"files"`
	Bytes      int64  `json:"bytes"`
	Bad        int    `json:"bad"`
	Skipped    int    `json:"skipped"`
	ReadErrors int    `json:"errors"`
	Compressed int    `json:"compressed"`
}
type ScanInfo struct {
	Busy    bool           `json:"busy"`
	Full    bool           `json:"full"`
	Done    int            `json:"done"`
	Total   int            `json:"total"`
	Updated int            `json:"updated"`
	Last    int64          `json:"last"`
	Read    int64          `json:"read"`
	Took    int64          `json:"took"`
	Warning string         `json:"warning,omitempty"`
	Sources []SourceStatus `json:"sources"`
}
type Scanner struct {
	lastDBCheck   time.Time
	ocPathsCached []string
	ocBytes       int64
	home, dir     string
	customHome    bool
	book          *Book
	gate          sync.Mutex
	mu            sync.RWMutex
	info          ScanInfo
	z             *zstd.Decoder
	watched       []fileSpec
	lastFull      time.Time
}

func newScanner(home, dir string, custom bool, b *Book) *Scanner {
	return &Scanner{home: home, dir: dir, customHome: custom, book: b}
}
func (s *Scanner) stats() ScanInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.info
	st.Sources = append([]SourceStatus{}, st.Sources...)
	return st
}
func (s *Scanner) publish(v ScanInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v.Sources = append([]SourceStatus(nil), v.Sources...)
	s.info = v
}

func (s *Scanner) roots() map[string][]string {
	home := s.home
	codex, claude := filepath.Join(home, ".codex"), filepath.Join(home, ".claude")
	if !s.customHome {
		if d := os.Getenv("CODEX_HOME"); filepath.IsAbs(d) {
			codex = d
		}
		if d := os.Getenv("CLAUDE_CONFIG_DIR"); filepath.IsAbs(d) {
			claude = d
		}
	}
	return map[string][]string{
		Codex:       {filepath.Join(codex, "sessions"), filepath.Join(codex, "archived_sessions")},
		Claude:      {filepath.Join(claude, "projects")},
		Antigravity: {filepath.Join(home, ".gemini", "antigravity", "brain")},
		Gemini:      {filepath.Join(home, ".gemini", "tmp")},
		OpenCode:    {filepath.Join(home, ".local", "share", "opencode", "storage", "message")},
		Imported:    {filepath.Join(s.dir, "imports")},
	}
}
func allowedFile(src, name string) bool {
	switch src {
	case Codex:
		return strings.HasSuffix(name, ".jsonl") || strings.HasSuffix(name, ".jsonl.zst")
	case Claude, Imported:
		return strings.HasSuffix(name, ".jsonl")
	case Antigravity:
		return (name == "transcript.jsonl" || name == "transcript_full.jsonl" || strings.Contains(filepath.ToSlash(name), "/chunks/")) && strings.HasSuffix(name, ".jsonl")
	case Gemini:
		return strings.HasPrefix(name, "session-") && (strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".jsonl"))
	case OpenCode:
		return strings.HasSuffix(name, ".json")
	}
	return false
}
func (s *Scanner) collect() ([]fileSpec, []SourceStatus) {
	roots := s.roots()
	var specs []fileSpec
	var stats []SourceStatus
	for _, src := range sources {
		st := SourceStatus{Source: src}
		for _, base := range roots[src] {
			_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					if !os.IsNotExist(err) {
						st.ReadErrors++
					}
					return nil
				}
				if d.Type()&os.ModeSymlink != 0 {
					return nil
				}
				if d.IsDir() {
					if p != base {
						name := d.Name()
						if name == "node_modules" || name == ".git" || name == "tool-results" || name == "file-history" || name == "attachments" {
							return fs.SkipDir
						}
						if src == Antigravity && filepath.Dir(p) != base && !strings.Contains(filepath.ToSlash(p), "/.system_generated") {
							return fs.SkipDir
						}
					}
					return nil
				}
				name := d.Name()
				if src == Antigravity {
					if !strings.Contains(filepath.ToSlash(p), "/.system_generated/logs/") {
						return nil
					}
					if name != "transcript.jsonl" && name != "transcript_full.jsonl" {
						name = p
					}
				}
				if src == Gemini && filepath.Base(filepath.Dir(p)) != "chats" {
					return nil
				}
				if !allowedFile(src, name) {
					return nil
				}
				f, e := d.Info()
				if e != nil {
					st.ReadErrors++
					return nil
				}
				if !f.Mode().IsRegular() {
					return nil
				}
				st.Files++
				st.Bytes += f.Size()
				if strings.HasSuffix(name, ".zst") {
					st.Compressed++
				}
				specs = append(specs, fileSpec{p, src, hashID(src + "\x00" + p), f.Size(), f.ModTime().UnixNano()})
				return nil
			})
		}
		stats = append(stats, st)
	}
	sort.Slice(specs, func(i, j int) bool { return specs[i].mtime > specs[j].mtime })
	return specs, stats
}

func tailGuard(f *os.File, pos int64) (uint64, error) {
	if pos == 0 {
		return 0, nil
	}
	var p [192]byte
	start := max(0, pos-int64(len(p)))
	n, e := f.ReadAt(p[:pos-start], start)
	if e != nil {
		return 0, e
	}
	return hashID(string(p[:n])), nil
}

// readLines caps memory even for very long base64 image and tool-output rows.
// A final partial JSON line in a growing file is left for the next pass.
func readLines(ctx context.Context, r io.Reader, st *FileState, emit func(Event)) error {
	const maxLine = 24 << 20
	br := bufio.NewReaderSize(r, 96<<10)
	var chunk []byte
	var pending int64
	var skip, irrelevant bool
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		raw, err := br.ReadSlice('\n')
		pending += int64(len(raw))
		if pending > maxLine {
			skip = true
			chunk = nil
		}
		if err == bufio.ErrBufferFull {
			if !skip && len(chunk) == 0 && st.Source == Codex && !bytes.Contains(raw[:512], []byte(`"turn_context"`)) && !bytes.Contains(raw[:512], []byte(`"token_count"`)) && !bytes.Contains(raw[:512], []byte(`"session_meta"`)) {
				skip = true
				irrelevant = true
			}
			if !skip {
				chunk = append(chunk, raw...)
			}
			continue
		}
		if err != nil && err != io.EOF {
			return err
		}
		if pending == 0 {
			return nil
		}
		line := raw
		if len(chunk) > 0 {
			line = append(chunk, raw...)
		}
		if !skip {
			if err == io.EOF && len(bytes.TrimSpace(line)) > 0 && !gjson.ValidBytes(bytes.TrimPrefix(line, []byte("\xef\xbb\xbf"))) {
				return nil
			}
			st.parse(line, emit)
		} else if !irrelevant {
			st.Errors++
		}
		st.Offset += pending
		if err == io.EOF {
			return nil
		}
		if cap(chunk) > 1<<20 {
			chunk = nil
		}
		chunk = chunk[:0]
		pending = 0
		skip = false
		irrelevant = false
	}
}

func (s *Scanner) read(ctx context.Context, x fileSpec, old FileState, emit func(Event)) (FileState, int64, error) {
	f, err := os.Open(x.path)
	if err != nil {
		return old, 0, err
	}
	defer f.Close()
	st := old
	zipped := strings.HasSuffix(x.path, ".zst")
	whole := strings.HasSuffix(x.path, ".json")
	if zipped || whole || st.Source == "" || x.size <= old.Size || old.Offset > x.size {
		st = initial(x.src, x.path)
	} else if g, e := tailGuard(f, old.Offset); e != nil || g != old.Guard {
		st = initial(x.src, x.path)
	}
	start := st.Offset
	if _, err = f.Seek(start, io.SeekStart); err != nil {
		return old, 0, err
	}
	var r io.Reader = io.LimitReader(f, x.size-start)
	switch {
	case whole:
		if x.size > 96<<20 {
			return old, 0, errors.New("文件过大")
		}
		raw, e := io.ReadAll(r)
		if e != nil {
			return old, 0, e
		}
		st.parse(raw, emit)
		st.Offset = x.size
	case zipped:
		if s.z == nil {
			s.z, err = zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true), zstd.WithDecoderMaxMemory(256<<20))
			if err != nil {
				return old, 0, err
			}
		}
		if err = s.z.Reset(r); err != nil {
			return old, 0, err
		}
		err = readLines(ctx, s.z, &st, emit)
		_ = s.z.Reset(nil)
		st.Offset = x.size
	default:
		err = readLines(ctx, r, &st, emit)
	}
	if err != nil {
		return old, x.size - start, err
	}
	st.Size = x.size
	st.MTime = x.mtime
	st.Guard, err = tailGuard(f, st.Offset)
	return st, x.size - start, err
}

func (s *Scanner) scan(ctx context.Context, force bool) (ScanInfo, error) {
	s.gate.Lock()
	defer s.gate.Unlock()
	start := time.Now()
	prev := s.stats()
	full := force || time.Since(s.lastFull) >= 15*time.Second || s.watched == nil
	var specs []fileSpec
	var statuses []SourceStatus
	if full {
		specs, statuses = s.collect()
		s.watched = append([]fileSpec(nil), specs...)
		s.lastFull = time.Now()
	} else {
		statuses = prev.Sources
		// Poll only recently active files between directory enumerations.
		for i, x := range s.watched {
			if i > 20 && x.mtime < start.Add(-10*time.Minute).UnixNano() {
				break
			}
			info, err := os.Stat(x.path)
			if err != nil {
				continue
			}
			if x.size != info.Size() || x.mtime != info.ModTime().UnixNano() {
				x.size = info.Size()
				x.mtime = info.ModTime().UnixNano()
				specs = append(specs, x)
				s.watched[i] = x
			}
		}
	}
	info := ScanInfo{Full: full, Sources: statuses, Last: prev.Last}
	status := map[string]*SourceStatus{}
	for i := range statuses {
		status[statuses[i].Source] = &statuses[i]
	}
	b := s.book
	// SQLite WAL commits may happen without a directory change. Check even
	// when the database isn't among the recently active JSONL files.
	oc := status[OpenCode]
	if full || force || time.Since(s.lastDBCheck) >= 30*time.Second {
		s.lastDBCheck = time.Now()
		s.ocPathsCached = s.ocPaths()
	}
	if !full {
		oc.Files -= oc.Databases
		oc.Bytes -= s.ocBytes
		oc.Databases = 0
	}
	s.ocBytes = 0
	for _, p := range s.ocPathsCached {
		if x, ok := ocSpec(p); ok {
			oc.Files++
			oc.Databases++
			oc.Bytes += x.size
			s.ocBytes += x.size
			specs = append(specs, x)
		}
	}
	var changes []fileSpec
	b.mu.RLock()
	for _, x := range specs {
		old, ok := b.files[x.id]
		if !ok || x.mtime != old.MTime || x.size != old.Size || (full && x.src == OpenCode && x.id == hashID("OpenCode SQLite "+x.path) && start.UnixMilli()-int64(old.Guard) > 900000) {
			changes = append(changes, x)
		}
		if full && ok {
			status[x.src].Bad += old.Errors
			status[x.src].Skipped += old.Repeats
		}
	}
	b.mu.RUnlock()
	info.Total = len(changes)
	info.Busy = info.Total > 0
	if info.Busy {
		s.publish(info)
	}
	batch := newFrame()
	lastPublish := time.Now()
	flush := func() error {
		n, e := b.commit(batch)
		info.Updated += n
		batch = newFrame()
		lastPublish = time.Now()
		s.publish(info)
		return e
	}
	var scanErr error
	for _, x := range changes {
		if ctx.Err() != nil {
			scanErr = ctx.Err()
			break
		}
		b.mu.RLock()
		old := b.files[x.id]
		b.mu.RUnlock()
		n := len(batch.Rows)
		reader := s.read
		if x.src == OpenCode && x.id == hashID("OpenCode SQLite "+x.path) {
			reader = readOC
		}
		st, read, err := reader(ctx, x, old, func(e Event) {
			if x.src == OpenCode {
				b.mu.RLock()
				idx, seen := b.byID[e.ID]
				unchanged := seen && b.local[idx].Counts == e.Counts
				b.mu.RUnlock()
				if unchanged {
					return
				}
			}
			batch.Rows = append(batch.Rows, e)
		})
		info.Read += read
		if err == nil {
			batch.Files[x.id] = st
			status[x.src].Bad += st.Errors - old.Errors
			status[x.src].Skipped += st.Repeats - old.Repeats
		} else {
			batch.Rows = batch.Rows[:n]
			status[x.src].ReadErrors++
			if !errors.Is(err, context.Canceled) {
				info.Warning = fmt.Sprintf("%s 有记录暂时无法读取，下次自动重试", x.src)
			}
		}
		info.Done++
		if len(batch.Rows) > 8000 || time.Since(lastPublish) > 700*time.Millisecond {
			if scanErr = flush(); scanErr != nil {
				break
			}
		}
	}
	if scanErr == nil && len(batch.Files) > 0 {
		scanErr = flush()
	}
	if s.z != nil {
		s.z.Close()
		s.z = nil
	}
	if scanErr == nil && len(changes) > 0 {
		scanErr = b.compact(false)
	}
	if scanErr != nil {
		info.Warning = "索引写入中断，将从上次进度恢复"
	}
	info.Took = time.Since(start).Milliseconds()
	info.Last = time.Now().UnixMilli()
	info.Busy = false
	s.publish(info)
	if info.Read > 64<<20 {
		runtime.GC()
	}
	return info, scanErr
}
