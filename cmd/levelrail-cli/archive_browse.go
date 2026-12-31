package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/kit/untrusted"
)

func runArchiveBrowse(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, urlP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "archive browse", "print the rows as JSON to stdout and nothing else", stderr)
	table := fs.String("table", "", "table inside the bundle (required)")
	limit := fs.Int("limit", 50, "max rows to return")
	offset := fs.Int("offset", 0, "rows to skip")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, archiveFlagsUsage(prog, "browse <id>", "Reads rows from one bundle without restoring it.\n\n  --table string       table inside the bundle (required)\n  --limit int          max rows to return (default 50)\n  --offset int         rows to skip"))
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, urlP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "archive browse", "an archive id", 1)
	if !ok {
		return exitUsage
	}
	if *table == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--table is required"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.BrowseArchive(context.Background(), rest[0], *table, *offset, *limit)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("browse archive %q: %w", rest[0], err))
	}
	return finishArchive(stdout, stderr, of, res, func() { printArchiveRows(stdout, res) })
}

func printArchiveRows(out io.Writer, res apiclient.ArchiveRows) {
	if len(res.Rows) == 0 {
		_, _ = fmt.Fprintf(out, "no rows (%d in %s)\n", res.Total, res.Table)
		return
	}
	seen := map[string]bool{}
	for _, row := range res.Rows {
		for k := range row {
			seen[k] = true
		}
	}
	cols := slices.Sorted(maps.Keys(seen))
	flat := strings.NewReplacer("\n", " ", "\t", " ")
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, strings.ToUpper(strings.Join(cols, "\t")))
	for _, row := range res.Rows {
		cells := make([]string, len(cols))
		for i, c := range cols {
			s, isString := row[c].(string)
			if !isString {
				if b, err := json.Marshal(row[c]); err == nil {
					s = string(b)
				}
			}
			cells[i] = flat.Replace(untrusted.Clean(s))
		}
		_, _ = fmt.Fprintln(tw, strings.Join(cells, "\t"))
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintf(out, "%d of %d rows in %s\n", len(res.Rows), res.Total, res.Table)
}
