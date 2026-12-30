package main

import "golang.org/x/sys/windows"

func sqliteLoader() func(string) uintptr {
	lib := windows.NewLazySystemDLL("winsqlite3.dll")
	return func(name string) uintptr {
		proc := lib.NewProc(name)
		if proc.Find() != nil {
			return 0
		}
		return proc.Addr()
	}
}
