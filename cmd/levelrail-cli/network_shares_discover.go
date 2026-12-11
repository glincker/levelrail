package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// Scanning needs an admin (root) token.
func runNetworkSharesDiscover(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 309e1285267b
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "network-shares discover", "print the scan result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, networkSharesDiscoverUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	res, err := client.DiscoverNetworkHosts(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("discover network hosts: %w", err))
	}

	if err := renderResult(stdout, of.Format, of.Query, res, func() { printNetworkDiscover(stdout, res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printNetworkDiscover(out io.Writer, res networkDiscoverResource) {
	if res.LimitedReason != "" {
		_, _ = fmt.Fprintf(out, "cannot scan: %s\n", res.Message)
		return
	}
	_, _ = fmt.Fprintf(out, "scanned: %s\n", strings.Join(res.Subnets, ", "))
	if res.Truncated {
		_, _ = fmt.Fprintln(out, "the address limit left part of the network unchecked (nas.discover.max_hosts)")
	}
	if res.Incomplete {
		_, _ = fmt.Fprintln(out, "the time limit ended the scan early (nas.discover.timeout_seconds)")
	}
	if len(res.Hosts) == 0 {
		_, _ = fmt.Fprintln(out, "no hosts found")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ADDRESS\tNAME\tVENDOR\tSERVICES")
	open := false
	for _, h := range res.Hosts {
		for _, s := range h.Services {
			open = open || s == "docker-api"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", h.IP, h.Name, h.Vendor, strings.Join(h.Services, ","))
	}
	_ = tw.Flush()
	if open {
		_, _ = fmt.Fprintln(out, "warning: docker-api means port 2375 is open, anyone on that network can control that Docker")
	}
}

func networkSharesDiscoverUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s network-shares discover [flags]

Scans the private networks the server is attached to for NAS and Docker
hosts (mDNS names, and ports 22, 445, 2049, 2375, 2376). Needs an admin token.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
