package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDatabasesImportCSV adds the rows of a CSV file to one table. The match is always previewed first.
func runDatabasesImportCSV(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var file, delimiter string
	var maps repeatedFlag
	var noHeader, emptyText, dryRun, yes bool
	c, code, ok := parseDBAccess(prog, "databases import-csv", "databases import-csv <database> [<schema>.]<table> --in FILE|- [flags]", args, 2, "a database and a table", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&file, "in", "", "CSV file to import, or - for stdin (required)")
		fs.Var(&maps, "map", "fill a table column from a file column, FILE_COLUMN=TABLE_COLUMN; an empty right side skips the column (repeatable)")
		fs.StringVar(&delimiter, "delimiter", ",", "column delimiter: a comma, semicolon, pipe or \"tab\"")
		fs.BoolVar(&noHeader, "no-header", false, "the first line is data; file columns are then named 1, 2 and so on")
		fs.BoolVar(&emptyText, "empty-text", false, "store an empty cell as empty text instead of NULL")
		fs.BoolVar(&dryRun, "dry-run", false, "only show how the file matches the table")
		fs.BoolVar(&yes, "yes", false, "skip the typed name confirmation")
	})
	if !ok {
		return code
	}
	if file == "" {
		return c.fail(newValidationError("--in is required: a CSV file, or - for stdin"))
	}
	if file == "-" && !yes && !dryRun {
		return c.fail(newValidationError("--in - needs --yes, stdin carries the file"))
	}
	if delimiter == "tab" {
		delimiter = "\t"
	}
	var text []byte
	var err error
	if file == "-" {
		text, err = io.ReadAll(stdin)
	} else {
		text, err = os.ReadFile(file) //nolint:gosec // the operator names the local file to import
	}
	if err != nil {
		return c.fail(fmt.Errorf("read %s: %w", file, err))
	}
	name := c.rest[0]
	schema, table, found := strings.Cut(c.rest[1], ".")
	if !found {
		schema, table = "public", schema
	}
	in := apiclient.DatabaseCSVImport{CSV: string(text), Delimiter: delimiter, NoHeader: noHeader, EmptyText: emptyText, DryRun: true}
	ctx := context.Background()
	plan, err := c.client.ImportDatabaseCSV(ctx, name, schema, table, in)
	if err != nil {
		return c.fail(fmt.Errorf("databases import-csv: %w", err))
	}
	in.Columns = plan.Columns
	for _, m := range maps {
		from, to, ok := strings.Cut(m, "=")
		if !ok {
			return c.fail(newValidationError("--map %q must be FILE_COLUMN=TABLE_COLUMN", m))
		}
		in.Columns[from] = to
	}
	if len(maps) > 0 {
		if plan, err = c.client.ImportDatabaseCSV(ctx, name, schema, table, in); err != nil {
			return c.fail(fmt.Errorf("databases import-csv: %w", err))
		}
	}
	if dryRun {
		return c.result(plan, func() { printCSVMatch(stdout, plan) })
	}
	if !yes {
		printCSVMatch(stderr, plan)
		if err := confirmDatabaseName(name, "", fmt.Sprintf("This adds %d rows to %s.%s in database %s.", plan.Rows, schema, table, name), stdin, stderr); err != nil {
			return c.fail(err)
		}
	}
	in.DryRun, in.Confirm = false, name
	res, err := c.client.ImportDatabaseCSV(ctx, name, schema, table, in)
	if err != nil {
		return c.fail(fmt.Errorf("databases import-csv: %w", err))
	}
	return c.result(res, func() {
		if res.Inserted == nil {
			_, _ = fmt.Fprintf(stdout, "imported into %s.%s in database %s; the number of added rows is unknown, the file has %d\n", schema, table, name, res.Rows)
			return
		}
		_, _ = fmt.Fprintf(stdout, "added %d rows to %s.%s in database %s\n", *res.Inserted, schema, table, name)
	})
}

func printCSVMatch(w io.Writer, plan apiclient.DatabaseCSVImportResult) {
	for _, from := range plan.FileColumns {
		to := plan.Columns[from]
		if to == "" {
			to = "(skipped)"
		}
		_, _ = fmt.Fprintf(w, "%s -> %s\n", from, to)
	}
	_, _ = fmt.Fprintf(w, "%d rows\n", plan.Rows)
}
