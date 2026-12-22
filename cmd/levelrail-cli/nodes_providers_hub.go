package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
)

func runNodesProvidersHub(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 181b672a267f
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes providers hub", "print the hub as JSON to stdout and nothing else", stderr)
	var provider string
	fs.StringVar(&provider, "provider", "", "provider id, built in or plugin (required, or pass it as the first argument)")
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		provider, args = args[0], args[1:]
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if provider == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--provider is required"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	hub, err := client.GetNodeProviderHub(context.Background(), provider)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("provider %q hub: %w", provider, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, hub, func() { printProviderHub(stdout, hub) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func hubMap(m map[string]any, key string) map[string]any {
	v, _ := m[key].(map[string]any)
	return v
}

func printProviderHub(out io.Writer, hub map[string]any) {
	p, c, s := hubMap(hub, "provider"), hubMap(hub, "credential"), hubMap(hub, "spend")
	_, _ = fmt.Fprintf(out, "%v (%v), credential stored=%v state=%v\n", p["name"], p["source"], c["stored"], c["state"])
	if pl := hubMap(hub, "plugin"); pl != nil {
		_, _ = fmt.Fprintf(out, "plugin %v enabled=%v signed=%v update=%v\n", pl["version"], pl["enabled"], pl["signed"], pl["update_available"])
	}
	_, _ = fmt.Fprintf(out, "spend committed=%v hourly=%v (micros of %v)\n", s["committed_micros"], s["hourly_burn_micros"], s["currency"])
	sv := hubMap(hub, "servers")
	_, _ = fmt.Fprintf(out, "servers active=%v counted=%v unknown_outcome=%v\n", sv["active_count"], s["counted_servers"], s["unknown_outcome_servers"])
	items, _ := sv["items"].([]any)
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SERVER\tREGION\tSIZE\tSTATE\tCOUNTED\tACTOR")
	for _, it := range items {
		m, _ := it.(map[string]any)
		_, _ = fmt.Fprintf(tw, "%v\t%v\t%v\t%v\t%v\t%v\n", m["name"], m["region"], m["size"], m["state"], m["counted_in_budget"], m["actor"])
	}
	_ = tw.Flush()
}
