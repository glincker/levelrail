package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/sourceupload"
)

// runMigrateHestia implements "migrate hestia <backup.tar>": a local preview that changes nothing.
func runMigrateHestia(prog string, args []string, stdout, stderr io.Writer) int {
	// ref: fe65bd144c2e
	fs := flag.NewFlagSet(prog+" migrate hestia", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var jsonOut bool
	fs.BoolVar(&jsonOut, "json", false, "print the plan as JSON to stdout and nothing else")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, migrateHestiaUsage(prog)) }
	file := ""
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return exitOK
			}
			return exitUsage
		}
		if fs.NArg() == 0 {
			break
		}
		if file != "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("%s", "migrate hestia takes one backup file"))
		}
		file, args = fs.Arg(0), fs.Args()[1:]
	}
	if file == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s", "migrate hestia needs a backup .tar file"))
	}

	f, err := os.Open(file) //nolint:gosec // operator named file
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s", err.Error()))
	}
	defer func() { _ = f.Close() }()
	plan, err := platformimport.ReadHestiaBackup(context.Background(), f, sourceupload.CleanEntry)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if jsonOut {
		return printJSONOrFail(stdout, stderr, plan)
	}
	printHestiaPlan(stdout, plan)
	return exitOK
}

func printHestiaPlan(out io.Writer, p platformimport.HestiaPlan) {
	_, _ = fmt.Fprintln(out, "Preview only, nothing was changed.")
	_, _ = fmt.Fprintf(out, "\nSites (%d):\n", len(p.Sites))
	for _, s := range p.Sites {
		_, _ = fmt.Fprintf(out, "  %s aliases=%q backend=%q bytes=%d\n", s.Domain, s.Aliases, s.Backend, s.Bytes)
	}
	_, _ = fmt.Fprintf(out, "\nDatabases (%d):\n", len(p.Databases))
	for _, d := range p.Databases {
		_, _ = fmt.Fprintf(out, "  %s (%s) bytes=%d\n", d.Name, d.Engine, d.Bytes)
	}
	if len(p.NotMoved) > 0 {
		_, _ = fmt.Fprintln(out, "\nCannot be moved as is:")
		for _, n := range p.NotMoved {
			_, _ = fmt.Fprintf(out, "  - %s\n", n)
		}
	}
}

func migrateHestiaUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s migrate hestia <backup.tar> [--json]

Reads a Hestia user backup on this machine and lists its sites,
databases and what cannot be moved. Nothing is uploaded, extracted or changed.
`, prog)
}
