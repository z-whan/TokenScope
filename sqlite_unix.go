//go:build !windows

package main

import (
	"github.com/ebitengine/purego"
	"runtime"
)

func sqliteLoader() func(string) uintptr {
	path := "libsqlite3.so.0"
	if runtime.GOOS == "darwin" {
		path = "/usr/lib/libsqlite3.dylib"
	}
	lib, e := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	return func(name string) uintptr {
		if e != nil {
			return 0
		}
		addr, _ := purego.Dlsym(lib, name)
		return addr
	}
}
