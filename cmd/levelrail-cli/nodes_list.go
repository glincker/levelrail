package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesList implements "nodes list": GET /api/v1/nodes, with
// optional q/limit/offset filtering, the same param names and shape
// "apps list"'s backend (internal/api/apps_list.go) already uses.
func runNodesList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes list", "print nodes as a JSON array to stdout and nothing else", stderr)
	var opts apiclient.ListNodesOptions
	fs.StringVar(&opts.Query, "q", "", "search node name and address")
	fs.IntVar(&opts.Limit, "limit", 0, "max nodes to return (default: every node)")
	var status, sortBy string
	fs.StringVar(&status, "status", "", "only nodes with this status (case-insensitive)")
	fs.StringVar(&sortBy, "sort", "", "sort by a field; prefix with - for descending (name, created or any JSON field)")
	fs.IntVar(&opts.Offset, "offset", 0, "skip this many nodes before the page starts")
	wo := registerWatch(fs, lookupEnv)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	return wo.run(stdout, jsonOut, func() int {

		// Status and sort are applied here, so the server must not page before them.
		fetch := opts
		local := status != "" || sortBy != ""
		if local {
			fetch.Limit, fetch.Offset = 0, 0
		}
		nodes, _, err := client.ListNodesFiltered(context.Background(), fetch)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list nodes: %w", err))
		}

		nodes = withLocalNode(context.Background(), client, nodes, opts)
		if local {
			nodes = applyListOpts(nodes, &listOpts{status: status, sort: sortBy})
			nodes = nodes[min(max(opts.Offset, 0), len(nodes)):]
			if opts.Limit > 0 {
				nodes = nodes[:min(opts.Limit, len(nodes))]
			}
		}

		return writeResult(stdout, stderr, of, nodes, func() {
			printNodesTable(stdout, prog, nodes)
			if status == "" {
				printServersWithoutNode(context.Background(), stdout, prog, client, nodes, opts)
			}
		})
	})
}

// withLocalNode adds the control plane server, except on filtered or paged lists.
func withLocalNode(ctx context.Context, client *apiclient.Client, nodes []nodeResource, opts apiclient.ListNodesOptions) []nodeResource {
	if opts.Query != "" || opts.Offset > 0 {
		return nodes
	}
	return client.WithLocalNode(ctx, nodes)
}

func nodesListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes list [flags]

Lists nodes, optionally filtered and paged. STATE says creating, enrolling, ready, offline,
cordoned, draining, drained, deleting or delete failed. Cloud servers that have no node yet,
or whose delete the provider has not confirmed, follow the unfiltered table.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --q string                search node name and address
  --limit int               max nodes to return (default: every node)
  --offset int              skip this many nodes before the page starts
  --status string           only nodes with this status (case-insensitive)
  --sort string             sort by a field such as name or created; prefix with - for descending
  --watch                  redraw on an interval until Ctrl+C
  --interval duration  redraw interval with --watch (env LEVELRAIL_WATCH_INTERVAL, default 5s)
  --json                    print nodes as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
