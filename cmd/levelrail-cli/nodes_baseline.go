package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesBaseline implements "nodes baseline <node>" and "nodes baseline accept <node> --revision R".
func runNodesBaseline(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 8627745dc8f4
	accept := len(args) > 0 && args[0] == "accept"
	name := "nodes baseline"
	if accept {
		args = args[1:]
		name += " accept"
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, name, "print the baseline as JSON to stdout and nothing else", stderr)
	revision := fs.String("revision", "", "the revision you reviewed (accept only)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesBaselineUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, name, "node id")
	if !ok {
		return exitUsage
	}
	if accept && strings.TrimSpace(*revision) == "" {
		return usageError(stderr, prog, name+" needs --revision from \"nodes baseline "+id+"\"")
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	call := client.GetNodeBaseline
	if accept {
		call = func(ctx context.Context, id string) (apiclient.NodeBaseline, error) {
			return client.AcceptNodeBaseline(ctx, id, strings.TrimSpace(*revision))
		}
	}
	res, err := call(context.Background(), id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("baseline of node %q: %w", id, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		if accept {
			_, _ = fmt.Fprintf(stdout, "node %s: baseline accepted\n", id)
			return
		}
		accepted := "never"
		if res.AcceptedAt != nil {
			accepted = res.AcceptedAt.Format(time.RFC3339) + " by " + res.AcceptedBy
		}
		_, _ = fmt.Fprintf(stdout, "snapshot: %s\naccepted: %s\n", res.SnapshotAt.Format(time.RFC3339), accepted)
		for _, s := range res.Sections {
			state := ""
			if !s.Readable {
				state = " (cannot be read)"
				if s.KeepsPrevious {
					state = " (cannot be read, the accepted copy is kept)"
				}
			}
			_, _ = fmt.Fprintf(stdout, "%s%s\n", s.Section, state)
			notes := map[string]string{}
			for _, d := range s.Details {
				if d.OptionsChanged {
					notes[d.Item] = " (options changed)"
				} else {
					notes[d.Item] = " (" + d.Old + " -> " + d.New + ")"
				}
			}
			for _, group := range []struct {
				mark  string
				items []string
			}{{"+", s.Added}, {"-", s.Removed}, {"~", s.Changed}} {
				for _, item := range group.items {
					_, _ = fmt.Fprintf(stdout, "  %s %s%s\n", group.mark, item, notes[item])
				}
			}
		}
		if res.Pending {
			_, _ = fmt.Fprintf(stdout, "to accept what is shown, run: %s nodes baseline accept %s --revision %s\n", prog, id, res.Revision)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func nodesBaselineUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes baseline <node> [flags]
  %[1]s nodes baseline accept <node> --revision R [flags]

Shows what differs between a server's latest configuration snapshot and the
accepted baseline, or accepts the snapshot so later changes are reported.
Needs a root token. Only the control plane's own server is snapshotted today.

Flags:
  --revision string      revision printed by "nodes baseline" (accept only)
  --token string         API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                 print the result as JSON to stdout, nothing else
  --output string        output format: json, ndjson, yaml, table, wide, text or name
  --query string         JMESPath expression to filter the result before printing
  -h, --help             show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
