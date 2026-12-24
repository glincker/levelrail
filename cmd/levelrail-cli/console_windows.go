//go:build windows

package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// enableConsoleANSI makes a classic console window draw color and --watch redraws instead of
// printing the escape sequences. The console outlives this process, so restore puts its mode back.
func enableConsoleANSI(files ...*os.File) (restore func()) {
	var undo []func()
	for _, f := range files {
		h := windows.Handle(f.Fd())
		var mode uint32
		if windows.GetConsoleMode(h, &mode) != nil || mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
			continue
		}
		if windows.SetConsoleMode(h, mode|windows.ENABLE_PROCESSED_OUTPUT|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) == nil {
			undo = append(undo, func() { _ = windows.SetConsoleMode(h, mode) })
		}
	}
	return func() {
		for _, u := range undo {
			u()
		}
	}
}
