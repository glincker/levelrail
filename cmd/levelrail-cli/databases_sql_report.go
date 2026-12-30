package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

const sqlReportUsage = `usage: %[1]s databases sql-report DATABASE SCHEDULE_ID [--json]                        show the delivery
       %[1]s databases sql-report DATABASE SCHEDULE_ID --channel ID|NAME [--when always|rows|match]
              [--format table|csv] [--column C --op '>' --value V]                 send results to a channel
       %[1]s databases sql-report DATABASE SCHEDULE_ID --off                             stop sending
`

// runDatabasesSQLReport implements "databases sql-report".
func runDatabasesSQLReport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: d4ebd6a4895e
	var f dataFlags
	fs := flag.NewFlagSet(prog+" databases sql-report", flag.ContinueOnError)
	fs.SetOutput(stderr)
	f.register(fs)
	var rep apiclient.SQLReport
	fs.StringVar(&rep.ChannelID, "channel", "", "notification channel id or name")
	fs.StringVar(&rep.When, "when", "rows", "always, rows or match")
	fs.StringVar(&rep.Format, "format", "table", "table or csv")
	fs.StringVar(&rep.MatchColumn, "column", "", "column to match")
	fs.StringVar(&rep.MatchOp, "op", "", "=, !=, >, < or contains")
	fs.StringVar(&rep.MatchValue, "value", "", "value to match")
	off := fs.Bool("off", false, "stop sending")
	pos, code, ok := parseInterspersed(fs, args)
	if !ok {
		return code
	}
	if err := resolveRefFlags(prog, fs, f.jsonOut, stderr); err != nil {
		return reportError(stdout, stderr, f.jsonOut, err)
	}
	if len(pos) != 2 {
		_, _ = fmt.Fprintf(stderr, sqlReportUsage, prog)
		return exitUsage
	}
	database, schedule, ctx := pos[0], pos[1], context.Background()
	client := apiClientFromFlags(prog, f.apiURL, "", f.profile, lookupEnv)
	var err error
	switch {
	case *off:
		err = client.DeleteSQLReport(ctx, database, schedule)
		rep = apiclient.SQLReport{}
	case rep.ChannelID != "":
		rep, err = client.SetSQLReport(ctx, database, schedule, rep)
	default:
		rep, err = client.GetSQLReport(ctx, database, schedule)
	}
	if err != nil {
		return reportError(stdout, stderr, f.jsonOut, fmt.Errorf("sql report of %q: %w", database, err))
	}
	return renderExternal(stdout, stderr, f.jsonOut, rep, func() {
		if rep.ChannelID == "" {
			_, _ = fmt.Fprintln(stdout, "not sent anywhere")
			return
		}
		_, _ = fmt.Fprintf(stdout, "channel %s, when %s, as %s\n", rep.ChannelID, rep.When, rep.Format)
		if rep.LastStatus != "" {
			_, _ = fmt.Fprintf(stdout, "last: %s\n", safeTerminalText(rep.LastStatus))
		}
	}, false)
}
