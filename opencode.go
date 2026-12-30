package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/ebitengine/purego"
	"github.com/tidwall/gjson"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Use the OS SQLite runtime. Only fixed SELECT statements are prepared, and
// the database is opened read-only, including committed WAL transactions.
type sqlAPI struct {
	open     func(string, *uintptr, int32, uintptr) int32
	close    func(uintptr) int32
	prepare  func(uintptr, string, int32, *uintptr, uintptr) int32
	step     func(uintptr) int32
	finalize func(uintptr) int32
	text     func(uintptr, int32) string
	busy     func(uintptr, int32) int32
}

var loadSQL = sync.OnceValues(func() (*sqlAPI, error) {
	api := new(sqlAPI)
	symbol := sqliteLoader()
	for name, fn := range map[string]any{"open_v2": &api.open, "close": &api.close, "prepare_v2": &api.prepare, "step": &api.step, "finalize": &api.finalize, "column_text": &api.text, "busy_timeout": &api.busy} {
		addr := symbol("sqlite3_" + name)
		if addr == 0 {
			return nil, errors.New("系统 SQLite 不可用")
		}
		purego.RegisterFunc(fn, addr)
	}
	return api, nil
})

func (api *sqlAPI) query(ctx context.Context, db uintptr, sql string, row func(func(int32) string)) error {
	var st uintptr
	rc := api.prepare(db, sql, -1, &st, 0)
	if st != 0 {
		defer api.finalize(st)
	}
	if rc != 0 {
		return fmt.Errorf("OpenCode SQLite prepare %d", rc)
	}
	col := func(n int32) string { return api.text(st, n) }
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch rc = api.step(st); rc {
		case 100:
			row(col)
		case 101:
			return nil
		default:
			return fmt.Errorf("OpenCode SQLite step %d", rc)
		}
	}
}

func (s *Scanner) ocPaths() []string {
	base := filepath.Join(s.home, ".local", "share")
	if !s.customHome {
		if p := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(p) {
			base = p
		}
		if p := os.Getenv("OPENCODE_DB"); filepath.IsAbs(p) {
			return []string{p}
		}
	}
	root := filepath.Join(base, "opencode")
	paths := []string{filepath.Join(root, "opencode.db")}
	list, _ := os.ReadDir(root)
	for _, f := range list {
		if strings.HasPrefix(f.Name(), "opencode-") && strings.HasSuffix(f.Name(), ".db") && f.Type().IsRegular() {
			paths = append(paths, filepath.Join(root, f.Name()))
		}
	}
	return paths
}
func ocSpec(p string) (fileSpec, bool) {
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return fileSpec{}, false
	}
	size, stamp := fi.Size(), fi.ModTime().UnixNano()
	if wal, e := os.Stat(p + "-wal"); e == nil {
		size += wal.Size()
		stamp = max(stamp, wal.ModTime().UnixNano())
		// A recycled WAL can keep the same file size and timestamp on
		// Windows. The first WAL-index header changes on commit. It only
		// hints at changes; SQLite still supplies the consistent snapshot.
		if f, e := os.Open(p + "-shm"); e == nil {
			var header [48]byte
			if n, e := f.Read(header[:]); e == nil && n == len(header) {
				stamp ^= int64(hashID(string(header[:])))
			}
			f.Close()
		}
	}
	return fileSpec{p, OpenCode, hashID("OpenCode SQLite " + p), size, stamp}, true
}

func readOC(ctx context.Context, x fileSpec, old FileState, emit func(Event)) (FileState, int64, error) {
	api, err := loadSQL()
	if err != nil {
		return old, 0, err
	}
	var db uintptr
	rc := api.open(x.path, &db, 1, 0)
	if db != 0 {
		defer api.close(db)
	}
	if rc != 0 {
		return old, 0, fmt.Errorf("OpenCode SQLite open %d", rc)
	}
	api.busy(db, 120)
	tables := map[string]bool{}
	err = api.query(ctx, db, "SELECT name FROM sqlite_master WHERE type='table' AND name IN ('message','session_message','session_v2','event')", func(col func(int32) string) { tables[col(0)] = true })
	if err != nil {
		return old, 0, err
	}
	if !tables["session_message"] && !tables["message"] {
		return old, 0, errors.New("不支持的 OpenCode 版本")
	}
	state := FileState{Source: OpenCode, Size: x.size, MTime: x.mtime}
	// Revisit recent rows for streaming completions, and periodically reconcile
	// old messages. File identity, counters and timestamps only are persisted.
	now := time.Now().UnixMilli()
	since := max(int64(0), old.Offset-120000)
	state.Guard = old.Guard
	if old.Guard == 0 || now-int64(old.Guard) > 900000 || x.size < old.Size || now < old.Offset {
		since = 0
		state.Guard = uint64(now)
	}
	state.Offset = now
	query := func(sql string) error {
		return api.query(ctx, db, sql, func(c func(int32) string) {
			t := gjson.Parse(c(4))
			e := Event{Source: OpenCode, ID: fingerprint(OpenCode, c(0)), Session: hashID(c(1)), At: unixMillis(c(2)), Model: cleanLabel(choose(c(3), unknown), 160), Project: projectName(c(5)), Kind: primary}
			if c(6) != "" {
				e.Kind = worker
			}
			if c(7) == "compaction" {
				e.Kind = checkpoint
			}
			e.Counts = Counts{In: t.Get("input").Int(), Out: t.Get("output").Int(), Think: t.Get("reasoning").Int(), Read: t.Get("cache.read").Int(), Write: t.Get("cache.write").Int()}
			if e.Sum() == 0 {
				return
			}
			if !e.valid() {
				state.Errors++
				return
			}
			emit(e)
		})
	}
	cutoff := strconv.FormatInt(since, 10)
	if tables["session_message"] && tables["session_v2"] {
		// OpenCode 2 stores one assistant message per model step. Compaction
		// amounts are repeated in session.usage.recorded, so select one source.
		sql := `SELECT m.id,m.session_id,coalesce(json_extract(m.data,'$.time.completed'),m.time_created),
   coalesce(json_extract(m.data,'$.model.id'),json_extract(m.data,'$.modelID'),json_extract(m.data,'$.model.modelID'),''),
   json_extract(m.data,'$.tokens'),coalesce(s.directory,''),coalesce(s.parent_id,''),m.type
   FROM session_message m JOIN session_v2 s ON s.id=m.session_id
   WHERE m.type='assistant' AND (m.time_updated>=` + cutoff + ` OR m.time_created>=` + cutoff + ` OR s.time_updated>=` + cutoff + `)
   AND (s.fork_session_id IS NULL OR m.time_created>=s.time_created)
   AND json_valid(m.data) AND json_type(m.data,'$.tokens')='object'`
		if err = query(sql); err != nil {
			return old, 0, err
		}
		if tables["event"] {
			err = query(`SELECT 'usage:'||e.id,e.aggregate_id,e.created,'',json_extract(e.data,'$.tokens'),coalesce(s.directory,''),coalesce(s.parent_id,''),coalesce(json_extract(e.data,'$.source'),'')
    FROM event e JOIN session_v2 s ON s.id=e.aggregate_id
    WHERE e.type LIKE 'session.usage.recorded%' AND e.created>=` + cutoff + ` AND json_valid(e.data) AND json_type(e.data,'$.tokens')='object'`)
			if err != nil {
				return old, 0, err
			}
		}
	}
	if tables["message"] {
		sql := `SELECT m.id,m.session_id,coalesce(json_extract(m.data,'$.time.completed'),m.time_created),
  coalesce(json_extract(m.data,'$.modelID'),''),json_extract(m.data,'$.tokens'),coalesce(json_extract(m.data,'$.path.cwd'),''),'','assistant'
  FROM message m WHERE (m.time_updated>=` + cutoff + ` OR m.time_created>=` + cutoff + `) AND json_valid(m.data) AND json_extract(m.data,'$.role')='assistant' AND json_type(m.data,'$.tokens')='object'`
		if tables["session_v2"] {
			sql += " AND NOT EXISTS (SELECT 1 FROM session_v2 s WHERE s.id=m.session_id)"
		}
		if err = query(sql); err != nil {
			return old, 0, err
		}
	}
	return state, 0, nil
}
