package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsEgressLog reads the persisted dry run lookups. It enforces nothing.
func runAppsEgressLog(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps egress log", "print the log as JSON to stdout and nothing else", stderr)
	limit := fs.Int("limit", 0, "most records to return (default: server setting)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps egress log <name> [--limit N] [flags]\n\nLists the saved lookups behind the egress dry run, newest first. They are\nkept while dns.query_log_retention_hours is above 0.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps egress log", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	result, err := client.AppEgressLog(context.Background(), name, *limit)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("egress log for app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, result, func() { printEgressLog(stdout, result) })
}

// egressLogResolverNote explains why the lookup list can be empty while denied rows exist.
const egressLogResolverNote = "Denied connections are counted by destination and do not depend on how the app resolves names. Lookups are listed only for apps using mesh DNS."

func printEgressLog(w io.Writer, r apiclient.EgressLog) {
	// The message only concerns the lookup list; denied rows are collected on their own setting.
	if r.Message != "" {
		_, _ = fmt.Fprintln(w, r.Message)
	}
	if len(r.Records) == 0 && len(r.Denied) == 0 {
		if r.Message == "" {
			_, _ = fmt.Fprintf(w, "no saved lookups or denied connections for %s yet\n%s\n", r.App, egressLogResolverNote)
		}
		return
	}
	if len(r.Records) == 0 {
		_, _ = fmt.Fprintln(w, egressLogResolverNote)
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	if len(r.Records) > 0 {
		_, _ = fmt.Fprintln(tw, "SEEN\tNAME\tREASON")
		for _, rec := range r.Records {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", rec.SeenAt.Format("2006-01-02 15:04:05"), rec.QName, rec.Reason)
		}
	}
	if len(r.Denied) > 0 {
		_, _ = fmt.Fprintln(tw, "LAST SEEN\tDESTINATION\tVERDICT\tCOUNT")
		for _, d := range r.Denied {
			_, _ = fmt.Fprintf(tw, "%s\t%s:%d/%s\t%s\t%d\n", d.LastSeen.Format("2006-01-02 15:04:05"), d.Host, d.Port, d.Proto, d.Verdict, d.Count)
		}
	}
	_ = tw.Flush()
}
