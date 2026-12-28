package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
)

const queryChartUsage = `usage: %[1]s databases query-chart DATABASE SAVED_QUERY_ID [--json]   print a saved query's cached result
`

// runDatabasesQueryChart implements "databases query-chart".
func runDatabasesQueryChart(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 80b5f2907715
	var f dataFlags
	fs := flag.NewFlagSet(prog+" databases query-chart", flag.ContinueOnError)
	fs.SetOutput(stderr)
	f.register(fs)
	pos, code, ok := parseInterspersed(fs, args)
	if !ok {
		return code
	}
	if len(pos) != 2 {
		_, _ = fmt.Fprintf(stderr, queryChartUsage, prog)
		return exitUsage
	}
	client := apiClientFromFlags(prog, f.apiURL, "", f.profile, lookupEnv)
	chart, err := client.GetQueryChart(context.Background(), pos[0], pos[1])
	if err != nil {
		return reportError(stdout, stderr, f.jsonOut, fmt.Errorf("query chart of %q: %w", pos[0], err))
	}
	return renderExternal(stdout, stderr, f.jsonOut, chart, func() {
		_, _ = fmt.Fprintln(stdout, safeTerminalText(strings.Join(chart.Columns, "\t")))
		for _, row := range chart.Rows {
			cells := make([]string, len(row))
			for i, v := range row {
				cells[i] = "NULL"
				if v != nil {
					cells[i] = *v
				}
			}
			_, _ = fmt.Fprintln(stdout, safeTerminalText(strings.Join(cells, "\t")))
		}
	}, false)
}
