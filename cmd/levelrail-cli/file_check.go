package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/fileintegrity"
)

const envFileCheckBaseline = "APP_FILE_CHECK_BASELINE"

// runFileCheck implements "file-check baseline|compare" for the machine it runs on.
func runFileCheck(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 815cda0058a0
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, fileCheckUsage(prog))
		return exitUsage
	}
	verb := args[0]
	switch verb {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, fileCheckUsage(prog))
		return exitOK
	case "baseline", "compare":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown file-check command %q\n\n%s", prog, verb, fileCheckUsage(prog))
		return exitUsage
	}

	fs := flag.NewFlagSet(prog+" file-check "+verb, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var baseline string
	var jsonOut bool
	fs.StringVar(&baseline, "baseline", "", "baseline file (default $"+envFileCheckBaseline+", else under the user config directory)")
	fs.BoolVar(&jsonOut, "json", false, "print the result as JSON and nothing else")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, fileCheckUsage(prog)) }
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if fs.NArg() > 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("file-check %s takes no arguments", verb))
	}
	if baseline == "" {
		baseline, _ = lookupEnv(envFileCheckBaseline)
	}
	if baseline == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("find config directory: %w", err))
		}
		baseline = filepath.Join(dir, filepath.Base(prog), "file-check.json")
	}

	ctx := context.Background()
	if verb == "baseline" {
		snap, err := fileintegrity.Scan(ctx, fileintegrity.Paths(lookupEnv), time.Now())
		if err == nil {
			err = fileintegrity.Save(baseline, snap)
		}
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return printJSONOrFail(stdout, stderr, map[string]any{"baseline": baseline, "files": len(snap.Files)})
		}
		_, _ = fmt.Fprintf(stdout, "Recorded %d file(s) in %s\n", len(snap.Files), baseline)
		return exitOK
	}

	base, err := fileintegrity.Load(baseline)
	if errors.Is(err, os.ErrNotExist) {
		return reportError(stdout, stderr, jsonOut, newValidationError("no baseline at %s: run \"%s file-check baseline\" first", baseline, prog))
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	now, err := fileintegrity.Scan(ctx, base.Roots, time.Now())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	report := fileintegrity.Compare(base, now)
	if jsonOut {
		if code := printJSONOrFail(stdout, stderr, report); code != exitOK {
			return code
		}
	} else {
		printFileCheckReport(stdout, report)
	}
	if !report.Clean() {
		return exitCheckFailed
	}
	return exitOK
}

func printFileCheckReport(out io.Writer, r fileintegrity.Report) {
	_, _ = fmt.Fprintf(out, "Baseline from %s: %d added, %d removed, %d changed, %d unchanged\n",
		r.BaselineAt.Format(time.RFC3339), len(r.Added), len(r.Removed), len(r.Changed), r.Unchanged)
	for _, c := range r.Added {
		_, _ = fmt.Fprintf(out, "  added    %q\n", c.Path)
	}
	for _, c := range r.Removed {
		_, _ = fmt.Fprintf(out, "  removed  %q\n", c.Path)
	}
	for _, c := range r.Changed {
		_, _ = fmt.Fprintf(out, "  changed  %q (%s)\n", c.Path, strings.Join(c.What, ", "))
	}
	if len(r.Unreadable) > 0 {
		_, _ = fmt.Fprintf(out, "%d file(s) could not be read; run as root to check them.\n", len(r.Unreadable))
	}
}

func fileCheckUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s file-check baseline [--baseline FILE] [--json]
  %[1]s file-check compare  [--baseline FILE] [--json]

Records hashes and permissions of a short list of system files on this machine,
and later reports what was added, removed or changed. No file contents are
stored and nothing keeps running. "compare" exits %[2]d when something differs,
so it can run from cron. Run as root to read root owned files.

The list comes from $%[3]s (comma separated files or directories);
the default covers accounts, sudo, SSH, cron, systemd units and the Docker
daemon config. Run "baseline" again after changing the list.
`, prog, exitCheckFailed, fileintegrity.EnvPaths)
}
