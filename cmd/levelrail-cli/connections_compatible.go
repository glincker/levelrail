package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runConnectionsCompatible(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 17faa01d64ec
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "connections compatible", "print the result as JSON to stdout and nothing else", stderr)
	consumer := fs.String("for", "", "what will use the keys (backup_target)")
	provider := fs.String("provider", "", "storage provider being set up")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, connectionsCompatibleUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if *consumer == "" || *provider == "" {
		_, _ = fmt.Fprintf(stderr, "%s: connections compatible needs --for and --provider\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	res, err := client.CompatibleConnections(context.Background(), *consumer, *provider)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("compatible connections: %w", err))
	}
	if res.Candidates == nil {
		res.Candidates = []apiclient.ReusableConnection{}
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printCompatibleConnections(stdout, res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printCompatibleConnections(out io.Writer, res apiclient.CompatibleConnections) {
	if len(res.Candidates) == 0 {
		_, _ = fmt.Fprintln(out, "No saved connection can be reused")
		if res.DeepLink != "" {
			_, _ = fmt.Fprintf(out, "Create a storage key at %s\n", res.DeepLink)
		}
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "REF\tPROVIDER\tLABEL\tSCOPE\tHEALTH\tVERIFIED\tWARNINGS")
	for _, c := range res.Candidates {
		verified := connectionTime(c.LastVerified)
		if verified == "" {
			verified = "-"
		}
		warnings := strings.Join(c.Warnings, ", ")
		if warnings == "" {
			warnings = "-"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", c.Ref, c.Provider, c.Label, c.Scope, c.Health, verified, warnings)
	}
	_ = tw.Flush()
}

func connectionsCompatibleUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s connections compatible --for backup_target --provider PROVIDER [flags]

Lists saved connections whose keys can be reused to set up a backup target.
Keys are never returned.

Flags:
  --for string            what will use the keys (backup_target)
  --provider string       storage provider being set up (aws, scaleway, r2, ...)
`+connectionsFlagHelp, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
