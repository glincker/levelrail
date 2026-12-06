package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/glincker/levelrail/internal/dbadvisor/migrationlint"
)

type lintFileResult struct {
	File     string                  `json:"file"`
	Findings []migrationlint.Finding `json:"findings"`
}

func databasesLintUsage(prog string) string {
	// ref: 5b0b4e7ebfa2
	return fmt.Sprintf(`Usage:
  %[1]s databases lint [flags] <file.sql ...>
  %[1]s databases lint [flags] -          read SQL from standard input

Checks migration SQL for data loss and table locking. Runs locally: no server,
no database connection, nothing is executed. It cannot know how large a table is.

Flags:
  --dialect postgres|mysql    SQL dialect (default postgres)
  --fail-on warn|critical     exit nonzero when a finding is at this severity or above (default: only warn)
  --json                      print JSON
`, prog)
}

// runDatabasesLint lints local SQL files. Flags come before the file names.
func runDatabasesLint(prog string, args []string, stdout, stderr io.Writer) int {
	return lintSQLFiles(prog, args, os.Stdin, stdout, stderr)
}

func lintSQLFiles(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(prog+" databases lint", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dialect := fs.String("dialect", migrationlint.DialectPostgres, "postgres or mysql")
	failOn := fs.String("fail-on", "", "warn or critical")
	jsonOut := fs.Bool("json", false, "print JSON")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, databasesLintUsage(prog)) }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if *failOn != "" && *failOn != migrationlint.SeverityWarn && *failOn != migrationlint.SeverityCritical {
		_, _ = fmt.Fprintf(stderr, "%s: --fail-on must be warn or critical\n", prog)
		return exitUsage
	}
	if _, err := migrationlint.NormalizeDialect(*dialect); err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: --%v\n", prog, err)
		return exitUsage
	}
	if fs.NArg() == 0 {
		fs.Usage()
		return exitUsage
	}
	results := make([]lintFileResult, 0, fs.NArg())
	total, failing := 0, 0
	for _, name := range fs.Args() {
		var data []byte
		var err error
		if name == "-" {
			data, err = io.ReadAll(stdin)
		} else {
			data, err = os.ReadFile(name) //nolint:gosec // the operator names the file to lint
		}
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: read %s: %v\n", prog, name, err)
			return exitValidation
		}
		res, err := migrationlint.Lint(string(data), *dialect, 0)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: lint %s: %v\n", prog, name, err)
			return exitValidation
		}
		results = append(results, lintFileResult{File: name, Findings: res.Findings})
		for _, f := range res.Findings {
			total++
			if *failOn == migrationlint.SeverityWarn || f.Severity == *failOn {
				failing++
			}
		}
	}
	if *jsonOut {
		if err := writeJSONValue(stdout, results); err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", prog, err)
			return exitValidation
		}
	} else {
		for _, r := range results {
			for _, f := range r.Findings {
				_, _ = fmt.Fprintf(stdout, "%s:%d: [%s] %s %s\n  %s\n  statement: %s\n  safer: %s\n", safeTerminalText(r.File), f.Line, f.Severity,
					f.Kind, safeTerminalText(f.Object), f.Message, safeTerminalText(f.Statement), safeTerminalText(f.Safer))
			}
		}
		_, _ = fmt.Fprintf(stdout, "%d finding(s) in %d file(s)\n", total, len(results))
	}
	if failing > 0 {
		return exitCheckFailed
	}
	return exitOK
}
