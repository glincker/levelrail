package main

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/casecheck"
	"github.com/glincker/levelrail/internal/sourceupload"
	"golang.org/x/text/unicode/norm"
)

const (
	envCaseCheckFiles   = "APP_CASECHECK_MAX_FILES"
	envCaseCheckTimeout = "APP_CASECHECK_TIMEOUT"
	defCaseCheckFiles   = 2000
	defCaseCheckTimeout = 5 * time.Second
	caseCheckShown      = 10
)

// printCaseWarnings is advice only: it never stops a deploy.
func printCaseWarnings(ctx context.Context, w io.Writer, plan sourceupload.Plan, lookupEnv func(string) (string, bool)) {
	// ref: feb60b78bdca
	ctx, cancel := context.WithTimeout(ctx, durationEnv(lookupEnv, envCaseCheckTimeout, defCaseCheckTimeout))
	defer cancel()
	files := make([]string, 0, len(plan.Files))
	for _, f := range plan.Files {
		files = append(files, f.Path)
	}
	var found []casecheck.Finding
	// Outside a Git work tree there are no tracked names to compare.
	if out, err := exec.CommandContext(ctx, "git", "-C", plan.Root, "-c", "core.fsmonitor=false", "ls-files", "-z").Output(); err == nil { //nolint:gosec // the folder being uploaded; its config must not start programs
		found = casecheck.Tracked(strings.Split(strings.TrimRight(string(out), "\x00"), "\x00"), files)
	}
	found = append(found, casecheck.Imports(ctx, plan.Root, files, envInt(lookupEnv, envCaseCheckFiles, defCaseCheckFiles))...)
	for i, f := range found {
		if i == caseCheckShown {
			_, _ = fmt.Fprintf(w, "warning: %d more names differ only by case\n", len(found)-i)
			break
		}
		where := f.File
		if f.Line > 0 {
			where = fmt.Sprintf("%s:%d", f.File, f.Line)
		}
		advice := "A Linux server treats these as different files."
		if !norm.NFC.IsNormalString(f.Wrote) || !norm.NFC.IsNormalString(f.Actual) {
			advice = "They may differ only in how an accented letter is encoded, which Linux treats as different files; rename with `git mv` to a new name and back."
		}
		_, _ = fmt.Fprintf(w, "warning: %s: %q is written but the file is %q. %s\n", where, f.Wrote, f.Actual, advice)
	}
}
