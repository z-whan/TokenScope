package main

import (
	"fmt"
	"os"
)

func showError(s string)            { fmt.Fprintln(os.Stderr, s) }
func activateWindow(int)            {}
func closeWindow(int)               {}
func runPanel(_ string, i Instance) { openInBrowser(i.ui()) }
func runShell(a *App) {
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-a.open:
			openInBrowser(a.instance.ui())
		}
	}
}
