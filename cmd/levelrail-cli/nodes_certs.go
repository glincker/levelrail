package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// runNodesCerts implements "nodes certs" (fleet table) and "nodes certs renew".
func runNodesCerts(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: ca3608990c0b
	renew := len(args) > 0 && args[0] == "renew"
	label, usage := "nodes certs", "list the agent CA and every node certificate, soonest expiry first"
	if renew {
		label, usage, args = "nodes certs renew", "asks agents inside the warning window to renew; dry run unless --apply", args[1:]
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var apply bool
	var nodes string
	if renew {
		fs.BoolVar(&apply, "apply", false, "request the renewals; without it only the dry-run list is shown")
		fs.StringVar(&nodes, "node", "", "limit to these node ids (comma separated)")
	}
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s [flags]\n\n%s\n\nFlags:\n", prog, label, usage)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	if !renew {
		fleet, err := client.ListNodeCertificates(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list node certificates: %w", err))
		}
		return finishCertsOutput(stdout, stderr, of, fleet, func() {
			tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "KIND\tNAME\tSTATE\tDAYS LEFT\tRENEWAL\tEXPIRES")
			for _, c := range fleet.Certificates {
				days, exp := "-", "-"
				if c.DaysRemaining != nil {
					days = fmt.Sprint(*c.DaysRemaining)
				}
				if c.NotAfter != nil {
					exp = c.NotAfter.Format("2006-01-02")
				}
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", c.Kind, c.Name, c.State, days, c.RenewalState, exp)
			}
			_ = tw.Flush()
		})
	}
	var ids []string
	for _, id := range strings.Split(nodes, ",") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	res, err := client.BulkRenewNodeCertificates(ctx, !apply, ids)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("renew node certificates: %w", err))
	}
	return finishCertsOutput(stdout, stderr, of, res, func() {
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "NODE\tACTION\tREASON")
		for _, it := range res.Items {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", it.Name, it.Action, it.Reason)
		}
		_ = tw.Flush()
		if res.DryRun {
			_, _ = fmt.Fprintf(stdout, "dry run: nothing changed; rerun with --apply to request the renewals\n")
		} else {
			_, _ = fmt.Fprintf(stdout, "%d renewal(s) requested\n", res.Requested)
		}
	})
}

func finishCertsOutput(stdout, stderr io.Writer, of outputFlags, v any, human func()) int {
	if err := renderResult(stdout, of.Format, of.Query, v, human); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
