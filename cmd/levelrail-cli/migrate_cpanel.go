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

// runMigrateCpanel implements "migrate cpanel <backup.tar.gz>": a local preview that changes nothing.
func runMigrateCpanel(prog string, args []string, stdout, stderr io.Writer) int {
	// ref: 015da7131330
	fs := flag.NewFlagSet(prog+" migrate cpanel", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var jsonOut bool
	fs.BoolVar(&jsonOut, "json", false, "print the plan as JSON to stdout and nothing else")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, migrateCpanelUsage(prog)) }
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
			return reportError(stdout, stderr, jsonOut, newValidationError("%s", "migrate cpanel takes one backup file"))
		}
		file, args = fs.Arg(0), fs.Args()[1:]
	}
	if file == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s", "migrate cpanel needs a backup .tar.gz file"))
	}

	f, err := os.Open(file) //nolint:gosec // operator named file
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s", err.Error()))
	}
	defer func() { _ = f.Close() }()
	plan, err := platformimport.ReadCPanelBackup(context.Background(), f, sourceupload.CleanEntry)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if jsonOut {
		return printJSONOrFail(stdout, stderr, plan)
	}
	printCPanelPlan(stdout, plan)
	return exitOK
}

func printCPanelPlan(out io.Writer, p platformimport.CPanelPlan) {
	_, _ = fmt.Fprintf(out, "Preview only, nothing was changed. Account %q, primary domain %q.\n", p.Account, p.PrimaryDomain)
	_, _ = fmt.Fprintf(out, "\nSites (%d):\n", len(p.Sites))
	for _, s := range p.Sites {
		_, _ = fmt.Fprintf(out, "  %s (%s) root=%q php=%q files=%d bytes=%d\n", s.Domain, s.Kind, s.DocumentRoot, s.PHPVersion, s.Files, s.Bytes)
	}
	_, _ = fmt.Fprintf(out, "\nDatabases (%d):\n", len(p.Databases))
	for _, d := range p.Databases {
		_, _ = fmt.Fprintf(out, "  %s (%s) bytes=%d\n", d.Name, d.Engine, d.Bytes)
	}
	_, _ = fmt.Fprintf(out, "\nMailboxes (%d):\n", len(p.Mailboxes))
	for _, m := range p.Mailboxes {
		_, _ = fmt.Fprintf(out, "  %s bytes=%d\n", m.Address, m.Bytes)
	}
	if len(p.NotMoved) > 0 {
		_, _ = fmt.Fprintln(out, "\nCannot be moved as is:")
		for _, n := range p.NotMoved {
			_, _ = fmt.Fprintf(out, "  - %s\n", n)
		}
	}
}

func migrateCpanelUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s migrate cpanel <backup.tar.gz> [--json]

Reads a cPanel account backup on this machine and lists its sites, databases,
mailboxes and what cannot be moved. Nothing is uploaded, extracted or changed.
`, prog)
}
