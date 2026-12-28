package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
)

const schemaHistoryUsage = `usage: %[1]s databases schema-history DATABASE [--json]   list schema changes and the deploys before them
`

// runDatabasesSchemaHistory implements "databases schema-history".
func runDatabasesSchemaHistory(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b57d00241e69
	var f dataFlags
	fs := flag.NewFlagSet(prog+" databases schema-history", flag.ContinueOnError)
	fs.SetOutput(stderr)
	f.register(fs)
	pos, code, ok := parseInterspersed(fs, args)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		_, _ = fmt.Fprintf(stderr, schemaHistoryUsage, prog)
		return exitUsage
	}
	client := apiClientFromFlags(prog, f.apiURL, "", f.profile, lookupEnv)
	h, err := client.GetSchemaHistory(context.Background(), pos[0])
	if err != nil {
		return reportError(stdout, stderr, f.jsonOut, fmt.Errorf("schema history of %q: %w", pos[0], err))
	}
	return renderExternal(stdout, stderr, f.jsonOut, h, func() {
		if len(h.Changes) == 0 {
			_, _ = fmt.Fprintln(stdout, "no schema changes recorded")
		}
		for _, e := range h.Changes {
			_, _ = fmt.Fprintf(stdout, "%s %s\n", e.At, safeTerminalText(strings.Join(e.Deploys, ",")))
			for _, c := range e.Changes {
				name := c.Schema + "." + c.Name
				if c.Table != "" {
					name = c.Schema + "." + c.Table + "." + c.Name
				}
				_, _ = fmt.Fprintf(stdout, "  %s %s %s\n", c.Kind, c.Object, safeTerminalText(name))
			}
		}
	}, false)
}
