// Package safego starts background workers that log a panic instead of ending the process.
package safego

import (
	"fmt"
	"log/slog"
	"runtime/debug"
)

// Go runs fn in a new goroutine; a panic is logged with the worker's name and stack.
func Go(name string, fn func()) {
	// ref: 26772a82e183
	go func() {
		defer Recover(name)
		fn()
	}()
}

// RecoverThen is the deferred form that logs like Recover, then runs fn so the caller can record the failure.
func RecoverThen(name string, fn func()) {
	if r := recover(); r != nil {
		logPanic(name, r)
		defer Recover(name)
		fn()
	}
}

// Recover is the deferred form of Go for code that already runs on its own goroutine.
func Recover(name string) {
	if r := recover(); r != nil {
		logPanic(name, r)
	}
}

func logPanic(name string, r any) {
	slog.Error("background worker panicked", slog.String("worker", name),
		slog.String("panic", fmt.Sprint(r)), slog.String("stack", string(debug.Stack())))
}
