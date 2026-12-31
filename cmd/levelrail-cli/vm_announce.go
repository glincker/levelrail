package main

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
)

const (
	envVMNotifyAfter     = "APP_VM_NOTIFY_AFTER"
	defaultVMNotifyAfter = "1m"
)

type vmAnnounce func(stderr io.Writer, lookupEnv vmruntime.Lookup, title, body string)

func systemAnnounce(stderr io.Writer, lookupEnv vmruntime.Lookup, title, body string) {
	// ref: b08c85a7bba1
	n, err := newFinishNotifier(stderr, lookupEnv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "note: no desktop notice: %v\n", err)
		return
	}
	n.send(title, body)
}

// announceDone tells someone who walked away that a long setup ended. A --json run is driven by
// another program, which does its own telling.
func (e *vmEnv) announceDone(sub string, jsonOut bool, err error, took time.Duration, stderr io.Writer, lookupEnv vmruntime.Lookup) {
	if e.announce == nil || jsonOut || errors.Is(err, errNotConfirmed) || (sub != "init" && sub != "recreate" && sub != "upgrade") {
		return
	}
	after, perr := watchEnvDuration(lookupEnv, envVMNotifyAfter, defaultVMNotifyAfter)
	if perr != nil || took < after {
		return
	}
	title := "The VM is ready"
	if err != nil {
		title = "The VM setup stopped"
	}
	e.announce(stderr, lookupEnv, title, "vm "+sub+" finished, see the terminal")
}
