package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

const pageRows = 4096

type Cursor struct {
	Count int    `json:"count"`
	Tag   string `json:"tag"`
}
type Delta struct {
	Quotas []Quota `json:"quotas,omitempty"`
	From   int     `json:"from"`
	Cursor Cursor  `json:"cursor"`
	More   bool    `json:"more"`
	Name   string  `json:"name"`
	Rows   []Event `json:"rows"`
}
type RemoteFile struct {
	Rows []Event `json:"rows"`
	Tag  string  `json:"tag"`
	Last int64   `json:"last"`
	From int     `json:"from,omitempty"`
}

func (m *Mesh) delta(since Cursor, c Config) Delta {
	m.chainMu.Lock()
	defer m.chainMu.Unlock()
	m.b.mu.RLock()
	defer m.b.mu.RUnlock()
	// Hash each prefix once. A rebuilt/changed prefix forces a full replace
	// instead of silently splicing data from different snapshots.
	if len(m.chain) == 0 || m.change != m.b.replacements || m.projectMode != c.ShowProjects || len(m.chain) > len(m.b.local)+1 {
		m.chain = []uint64{fingerprint(c.ID, c.Salt, c.ShowProjects)}
		m.change = m.b.replacements
		m.projectMode = c.ShowProjects
	}
	for i := len(m.chain) - 1; i < len(m.b.local); i++ {
		r := m.b.local[i]
		m.chain = append(m.chain, fingerprint(m.chain[i], r))
	}
	from := since.Count
	if from < 0 || from >= len(m.chain) || shortID(m.chain[from]) != since.Tag {
		from = 0
	}
	end := min(from+pageRows, len(m.b.local))
	part := Delta{From: from, Name: c.Name, More: end < len(m.b.local), Cursor: Cursor{end, shortID(m.chain[end])}, Rows: make([]Event, end-from)}
	copy(part.Rows, m.b.local[from:end])
	part.Quotas = m.b.allowances["local"]
	if !c.ShowProjects {
		for i := range part.Rows {
			r := &part.Rows[i]
			if r.Project != "" {
				r.Project = private + " " + shortID(hashID(c.Salt + r.Project))[:6]
			}
		}
	}
	return part
}

func (m *Mesh) peerPath(id string) string {
	return filepath.Join(m.b.dir, "peer-"+shortID(hashID(id))+".json.gz")
}
func validRemote(r Event) bool {
	return r.valid() && cleanLabel(r.Model, 160) == r.Model && cleanLabel(r.Project, 160) == r.Project
}
func (m *Mesh) loadPeer(id string) {
	file, e := os.Open(m.peerPath(id))
	if e != nil {
		return
	}
	defer file.Close()
	z, e := gzip.NewReader(file)
	if e != nil {
		return
	}
	defer z.Close()
	decoder := json.NewDecoder(io.LimitReader(z, 384<<20))
	var all []Event
	var last RemoteFile
	for {
		var data RemoteFile
		if e := decoder.Decode(&data); e == io.EOF {
			break
		} else if e != nil || data.From != len(all) || len(data.Tag) != 16 {
			return
		}
		for _, r := range data.Rows {
			if !validRemote(r) {
				return
			}
		}
		all = append(all, data.Rows...)
		last = data
	}
	m.b.setRemote(id, all)
	m.states[id] = PeerStatus{Last: last.Last, Count: len(all)}
	m.cursors[id] = last.Tag
}

// A concatenation of independent gzip members avoids re-encoding and
// rewriting months of history on every small update.
func appendMember(path string, raw []byte) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, err := f.Seek(0, io.SeekEnd)
	if err == nil {
		_, err = f.Write(raw)
		if err != nil {
			_ = f.Truncate(n)
		}
	}
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}
func encodeRemote(data RemoteFile) ([]byte, error) {
	var buf bytes.Buffer
	z, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if e := json.NewEncoder(z).Encode(data); e != nil {
		return nil, e
	}
	if e := z.Close(); e != nil {
		return nil, e
	}
	return buf.Bytes(), nil
}

func (m *Mesh) syncOne(p Peer) {
	m.mu.Lock()
	st := m.states[p.ID]
	if m.server == nil || st.Syncing || m.cfg.get().Peers[p.ID].Key != p.Key {
		m.mu.Unlock()
		return
	}
	st.Syncing = true
	m.states[p.ID] = st
	ctx := m.ctx
	tag := m.cursors[p.ID]
	m.mu.Unlock()
	err := m.pull(ctx, p, tag)
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.cfg.get().Peers[p.ID]; !ok {
		return
	}
	st = m.states[p.ID]
	st.Syncing = false
	if err == nil {
		st.Last = time.Now().UnixMilli()
		st.Error = ""
	} else if ctx.Err() == nil {
		st.Error = err.Error()
	}
	m.states[p.ID] = st
}

func (m *Mesh) pull(ctx context.Context, p Peer, tag string) error {
	m.b.mu.RLock()
	count := len(m.b.remote[p.ID])
	m.b.mu.RUnlock()
	cursor := Cursor{count, tag}
	from := count
	var rows []Event
	var name string
	var changed bool
	var quotas []Quota
	for page := 0; ; page++ {
		var part Delta
		if e := m.post(ctx, p.IP, p.Port, "/v1/usage", p.Key, cursor, &part); e != nil {
			return e
		}
		if (part.From != cursor.Count && (page > 0 || part.From != 0)) || part.Cursor.Count != part.From+len(part.Rows) ||
			len(part.Rows) > pageRows || part.Cursor.Count > 1_000_000 || (part.More && len(part.Rows) == 0) || len(part.Cursor.Tag) != 16 {
			return errors.New("同步进度不一致，请稍后重试")
		}
		name = cleanLabel(part.Name, 80)
		quotas = part.Quotas
		for _, r := range part.Rows {
			if !validRemote(r) {
				return errors.New("对端的用量格式不正确")
			}
		}
		if page == 0 {
			changed = cursor != part.Cursor || part.More
			from = part.From
		}
		if changed {
			rows = append(rows, part.Rows...)
		}
		cursor = part.Cursor
		if !part.More {
			break
		}
	}
	var raw []byte
	if changed {
		var e error
		raw, e = encodeRemote(RemoteFile{rows, cursor.Tag, time.Now().UnixMilli(), from})
		if e != nil {
			return errors.New("无法生成设备缓存")
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil || m.server == nil || m.cfg.get().Peers[p.ID].Key != p.Key {
		return context.Canceled
	}
	if name != "" && name != p.Name {
		_ = m.cfg.update(func(c *Config) { p.Name = name; c.Peers[p.ID] = p })
	}
	m.b.setQuotas(p.ID, quotas)
	if changed {
		write := appendMember
		if from == 0 {
			write = writeAtomic
		}
		if err := write(m.peerPath(p.ID), raw); err != nil {
			m.cursors[p.ID] = ""
			return errors.New("无法保存设备缓存")
		}
		if from == 0 {
			m.b.setRemote(p.ID, rows)
		} else {
			m.b.mu.Lock()
			for i := range rows {
				m.b.normalize(&rows[i])
			}
			m.b.remote[p.ID] = append(m.b.remote[p.ID], rows...)
			m.b.version.Add(1)
			m.b.mu.Unlock()
		}
		m.cursors[p.ID] = cursor.Tag
		st := m.states[p.ID]
		st.Count = cursor.Count
		m.states[p.ID] = st
	}
	return nil
}
func (m *Mesh) loop(ctx context.Context) {
	var retry time.Time
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		manual := false
		select {
		case <-ctx.Done():
			return
		case <-m.kick:
			manual = true
		case <-timer.C:
		}
		c := m.cfg.get()
		m.mu.Lock()
		active := m.server != nil
		m.mu.Unlock()
		if c.Network && !active && (manual || time.Now().After(retry)) {
			if err := m.start(ctx); err != nil {
				retry = time.Now().Add(time.Minute)
			}
		}
		if c.Network && (c.Live || manual) {
			for _, p := range c.Peers {
				go m.syncOne(p)
			}
		}
		timer.Reset(time.Duration(max(6, c.Seconds*2)) * time.Second)
	}
}
