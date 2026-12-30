package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestLocalProfile(t *testing.T) {
	if os.Getenv("TS_LOCAL_TEST") != "1" {
		t.Skip("only for opt-in profiling")
	}
	home, _ := os.UserHomeDir()
	dir := filepath.Join(".work", "profile")
	os.MkdirAll(dir, 0700)
	b := emptyBook(dir)
	start := time.Now()
	if e := b.restore(); e != nil {
		t.Fatal(e)
	}
	t.Log("restore", time.Since(start), len(b.local))
	s := newScanner(home, dir, false, b)
	for i := range 3 {
		info, err := s.scan(context.Background(), i < 2)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("scan %+v", info)
		if i == 0 {
			ct := make(map[string]int)
			u := make(map[string]Counts)
			for _, r := range b.local {
				k := r.Source + " " + r.Model
				v := u[k]
				v.add(r.Counts)
				u[k] = v
				ct[k]++
			}
			for k, v := range u {
				fmt.Printf("%s: %d records, %d tokens %+v\n", k, ct[k], v.Sum(), v)
			}
		}
	}
	var m runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m)
	t.Log("mem", m.HeapAlloc>>20, m.Sys>>20, len(b.local), "active quota", len(b.quotas()))
}
