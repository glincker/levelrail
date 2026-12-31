package main

import (
	"context"
	"fmt"
	"io"
	"os"
)

func runDatabasesReport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases report", "print the report as JSON to stdout and nothing else", stderr)
	file := fs.String("file", "", "write the markdown report to this file")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s databases report <name> [--file PATH] [flags]\n\nSize, growth, last backup, last restore drill and slow query counts in one report.\n\nFlags:\n", prog))
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "databases report", "database name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	res, err := client.GetDatabaseReport(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get report for database %q: %w", name, err))
	}
	doc, err := client.DownloadDatabaseReport(context.Background(), name)
	if err == nil && *file != "" {
		err = os.WriteFile(*file, doc, 0o600)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("download report for database %q: %w", name, err))
	}
	return writeResult(stdout, stderr, of, res, func() {
		if *file != "" {
			_, _ = fmt.Fprintf(stdout, "wrote %s\n", *file)
			return
		}
		_, _ = stdout.Write(doc)
	})
}
