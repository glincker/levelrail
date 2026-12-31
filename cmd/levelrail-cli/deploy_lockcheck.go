package main

import (
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/lockcheck"
	"github.com/glincker/levelrail/internal/sourceupload"
)

const (
	envLockCheckBytes = "APP_LOCKCHECK_MAX_BYTES"
	defLockCheckBytes = 8 << 20
)

// printLockWarnings is advice only: it never stops a deploy.
func printLockWarnings(w io.Writer, plan sourceupload.Plan, lookupEnv func(string) (string, bool)) {
	// ref: fa56372c674c
	files := make([]string, 0, len(plan.Files))
	for _, f := range plan.Files {
		files = append(files, f.Path)
	}
	for _, f := range lockcheck.Check(plan.Root, files, int64(envInt(lookupEnv, envLockCheckBytes, defLockCheckBytes))) {
		_, _ = fmt.Fprintf(w, "warning: %s %s\n", f.File, f.Message)
	}
}
