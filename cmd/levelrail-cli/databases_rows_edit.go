package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/glincker/levelrail/internal/apiclient"
)

const databasesRowsEditUsage = "databases rows edit <name> <schema> <table> --changes FILE|- (--dry-run | --yes) [flags]"

func runDatabasesRows(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b69cd4bda323
	if len(args) == 0 || args[0] != "edit" {
		_, _ = fmt.Fprintf(stderr, "usage: %s %s\n", prog, databasesRowsEditUsage)
		return exitUsage
	}
	var yes, dryRun bool
	var file string
	c, code, ok := parseDBAccess(prog, "databases rows edit", databasesRowsEditUsage, args[1:], 3, "a database name, a schema and a table", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&file, "changes", "", `JSON array of {"op":"update|insert|delete","original":{},"values":{}}, file or - for stdin (required)`)
		fs.BoolVar(&dryRun, "dry-run", false, "print the SQL and change nothing")
		fs.BoolVar(&yes, "yes", false, "confirm the change to live data")
	})
	if !ok {
		return code
	}
	name, schema, table := c.rest[0], c.rest[1], c.rest[2]
	if file == "" {
		return c.fail(newValidationError("--changes is required"))
	}
	if !dryRun && !yes {
		return c.fail(newValidationError("nothing was changed: add --yes to edit rows of %s.%s in database %q, or --dry-run to see the SQL", schema, table, name))
	}
	var raw []byte
	var err error
	if file == "-" {
		raw, err = io.ReadAll(os.Stdin)
	} else {
		raw, err = os.ReadFile(file) //nolint:gosec // the operator names their own file
	}
	if err != nil {
		return c.fail(fmt.Errorf("read --changes: %w", err))
	}
	req := apiclient.RowEditRequest{DryRun: dryRun}
	if err := json.Unmarshal(raw, &req.Changes); err != nil || len(req.Changes) == 0 {
		return c.fail(newValidationError("--changes must be a non-empty JSON array of changes"))
	}
	if !dryRun {
		req.Confirm = name
	}
	v, err := c.client.EditDatabaseRows(context.Background(), name, schema, table, req)
	if err != nil {
		return c.fail(fmt.Errorf("edit rows of %s.%s in database %q: %w", schema, table, name, err))
	}
	return c.result(v, func() {
		for _, s := range v.Statements {
			_, _ = fmt.Fprintln(stdout, safeTerminalText(s))
		}
		verb := "applied"
		if !v.Applied {
			verb = "not applied (dry run)"
		}
		_, _ = fmt.Fprintf(stdout, "%s: %d updated, %d inserted, %d deleted\n", verb, v.Updated, v.Inserted, v.Deleted)
		if v.ReferencedBy != "" {
			_, _ = fmt.Fprintf(stdout, "referenced by: %s\n", safeTerminalText(v.ReferencedBy))
		}
		if v.NoUndo {
			_, _ = fmt.Fprintln(stdout, "these changes cannot be undone")
		}
	})
}
