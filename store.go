package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/gob"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Local requests are indexed once. Checkpoints and the rows they describe
// are in the same checksummed frame. An interrupted last append is replayed
// from the previous cursor on the next start.
const indexName = "usage-1.bin"
const maxFrame = 96 << 20

type Frame struct {
	Files map[uint64]FileState
	Rows  []Event
}

func newFrame() Frame { return Frame{Files: make(map[uint64]FileState)} }

type Book struct {
	allowances   map[string][]Quota
	mu           sync.RWMutex
	version      atomic.Uint64
	local        []Event
	byID         map[uint64]int
	labels       map[string]string
	remote       map[string][]Event
	files        map[uint64]FileState
	dir          string
	frames       int
	writes       int
	replacements uint64
}

func emptyBook(dir string) *Book {
	b := &Book{dir: dir, files: make(map[uint64]FileState), labels: make(map[string]string), remote: make(map[string][]Event), byID: make(map[uint64]int)}
	b.version.Store(1)
	return b
}

// Intern recurring labels, avoiding references to the original JSON buffers.
func (b *Book) intern(v string) string {
	if v == "" {
		return ""
	}
	if u, ok := b.labels[v]; ok {
		return u
	}
	u := strings.Clone(v)
	b.labels[u] = u
	return u
}
func (b *Book) normalize(e *Event) {
	e.Project = b.intern(e.Project)
	e.Model = b.intern(e.Model)
	e.Kind = b.intern(e.Kind)
	e.Source = b.intern(e.Source)
}

func (b *Book) merge(f Frame) int {
	changed := 0
	for id, s := range f.Files {
		s.Model = b.intern(s.Model)
		s.Project = b.intern(s.Project)
		s.Source = b.intern(s.Source)
		s.Kind = b.intern(s.Kind)
		b.files[id] = s
	}
	for _, r := range f.Rows {
		b.normalize(&r)
		if idx, ok := b.byID[r.ID]; ok {
			prev := b.local[idx]
			// Claude and a few JSONL gateways can repeat partial blocks.
			// Prefer the complete version and keep one request.
			if r.Sum() > prev.Sum() || (r.Sum() == prev.Sum() && r.Extra < prev.Extra) {
				if prev.At < r.At {
					r.At = prev.At
				}
				b.local[idx] = r
				b.replacements++
				changed++
			}
			continue
		}
		b.byID[r.ID] = len(b.local)
		b.local = append(b.local, r)
		changed++
	}
	if changed > 0 || len(f.Files) > 0 {
		b.version.Add(1)
	}
	b.writes += len(f.Rows)
	b.frames++
	return changed
}

func (b *Book) setRemote(id string, rows []Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range rows {
		b.normalize(&rows[i])
	}
	if rows == nil {
		delete(b.remote, id)
	} else {
		b.remote[id] = rows
	}
	b.version.Add(1)
}

func encodeFrame(f Frame) ([]byte, error) {
	var buf bytes.Buffer
	buf.Write(make([]byte, 8))
	// Small incremental writes are cheaper uncompressed.
	if len(f.Rows) > 80 || len(f.Files) > 50 {
		buf.WriteByte(1)
		z, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
		if err := gob.NewEncoder(z).Encode(f); err != nil {
			return nil, err
		}
		if err := z.Close(); err != nil {
			return nil, err
		}
	} else {
		buf.WriteByte(0)
		if err := gob.NewEncoder(&buf).Encode(f); err != nil {
			return nil, err
		}
	}
	data := buf.Bytes()
	if len(data)-8 > maxFrame {
		return nil, errors.New("历史索引超出单块上限")
	}
	binary.LittleEndian.PutUint32(data, uint32(len(data)-8))
	binary.LittleEndian.PutUint32(data[4:], crc32.ChecksumIEEE(data[8:]))
	return data, nil
}

func decodeFrame(data []byte) (f Frame, err error) {
	if len(data) < 2 {
		return f, io.ErrUnexpectedEOF
	}
	var r io.Reader = bytes.NewReader(data[1:])
	if data[0] == 1 {
		z, e := gzip.NewReader(r)
		if e != nil {
			return f, e
		}
		defer z.Close()
		r = io.LimitReader(z, maxFrame*4)
	} else if data[0] != 0 {
		return f, errors.New("索引版本错误")
	}
	err = gob.NewDecoder(r).Decode(&f)
	return
}

func (b *Book) restore() error {
	file, err := os.OpenFile(filepath.Join(b.dir, indexName), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	var offset int64
	for {
		var head [8]byte
		_, err = io.ReadFull(file, head[:])
		if err == io.EOF {
			return nil
		}
		if err != nil {
			break
		}
		n := binary.LittleEndian.Uint32(head[:])
		if n > maxFrame || n < 2 {
			break
		}
		buf := make([]byte, n)
		if _, err = io.ReadFull(file, buf); err != nil || crc32.ChecksumIEEE(buf) != binary.LittleEndian.Uint32(head[4:]) {
			break
		}
		frame, err := decodeFrame(buf)
		if err != nil {
			break
		}
		b.merge(frame)
		offset += int64(8 + n)
	}
	// Preserve the original when the damage is larger than a partial append.
	if info, e := file.Stat(); e == nil && info.Size()-offset > 8 {
		file.Seek(offset, io.SeekStart)
		if bad, e := os.OpenFile(filepath.Join(b.dir, "index-tail.bad"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600); e == nil {
			_, _ = io.Copy(bad, file)
			bad.Close()
		}
	}
	if err = file.Truncate(offset); err != nil {
		return err
	}
	return nil
}
func writeAtomic(name string, raw []byte) error {
	dir := filepath.Dir(name)
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), name)
	}
	return err
}
func (b *Book) commit(f Frame) (int, error) {
	if len(f.Files) == 0 && len(f.Rows) == 0 {
		return 0, nil
	}
	data, err := encodeFrame(f)
	if err != nil {
		return 0, err
	}
	file, err := os.OpenFile(filepath.Join(b.dir, indexName), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return 0, err
	}
	pos, err := file.Seek(0, io.SeekEnd)
	if err == nil {
		_, err = file.Write(data)
		if err != nil {
			_ = file.Truncate(pos)
		}
	}
	if e := file.Close(); err == nil {
		err = e
	}
	if err != nil {
		return 0, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.merge(f), nil
}
func (b *Book) compact(force bool) error {
	// Only the single local scanner writes the journal.
	if !force && b.frames < 1600 && b.writes < len(b.local)*2+4000 {
		return nil
	}
	b.mu.RLock()
	data, err := encodeFrame(Frame{b.files, b.local})
	b.mu.RUnlock()
	if err != nil {
		return err
	}
	if err = writeAtomic(filepath.Join(b.dir, indexName), data); err == nil {
		b.frames = 1
		b.writes = len(b.local)
	}
	return err
}
func (b *Book) quotas() []Limit {
	b.mu.RLock()
	defer b.mu.RUnlock()
	var latest [2]Limit
	for _, s := range b.files {
		for i, l := range s.Limits {
			if l.At > latest[i].At {
				latest[i] = l
			}
		}
	}
	var result []Limit
	for _, v := range latest {
		if v.At != 0 && (v.Reset > time.Now().UnixMilli() || v.Reset == 0) {
			result = append(result, v)
		}
	}
	return result
}
