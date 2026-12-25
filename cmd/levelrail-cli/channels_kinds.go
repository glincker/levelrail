package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runChannelsKinds implements "channels kinds": GET /api/v1/plugin-channel-kinds.
func runChannelsKinds(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: fa4f034df39f
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "channels kinds", "print plugin channel kinds as a JSON array to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, channelsKindsUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	kinds, err := client.ListPluginChannelKinds(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list plugin channel kinds: %w", err))
	}

	if err := renderResult(stdout, of.Format, of.Query, kinds, func() { printPluginChannelKinds(prog, stdout, kinds) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printPluginChannelKinds(prog string, out io.Writer, kinds []apiclient.PluginChannelKind) {
	if len(kinds) == 0 {
		_, _ = fmt.Fprintf(out, "no notification plugins installed: run \"%s plugins marketplace search\" to find one\n", prog)
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KIND\tRUNNING\tDESCRIPTION")
	for _, k := range kinds {
		_, _ = fmt.Fprintf(tw, "plugin:%s\t%t\t%s\n", k.Name, k.Running, k.Description)
	}
	_ = tw.Flush()
}

func channelsKindsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s channels kinds [flags]

Lists the channel kinds added by installed notification plugins.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print plugin channel kinds as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
