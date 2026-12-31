package main

import (
	"context"
	"fmt"
	"io"
	"os"
)

func runDatabasesSchemaExport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases schema-export", "print the document as JSON to stdout and nothing else", stderr)
	format := fs.String("format", "markdown", "markdown or mermaid")
	file := fs.String("file", "", "write to this file instead of stdout")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s databases schema-export <name> [--format markdown|mermaid] [--file PATH] [flags]\n\nExports tables, columns and foreign keys. No row data or column defaults.\n\nFlags:\n", prog))
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "databases schema-export", "database name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	doc, err := client.ExportDatabaseSchema(context.Background(), name, *format)
	if err == nil && *file != "" {
		err = os.WriteFile(*file, doc, 0o600)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("export schema of database %q: %w", name, err))
	}
	res := map[string]string{"database": name, "format": *format, "document": string(doc)}
	return writeResult(stdout, stderr, of, res, func() {
		if *file != "" {
			_, _ = fmt.Fprintf(stdout, "wrote %s\n", *file)
			return
		}
		_, _ = stdout.Write(doc)
	})
}
