package main

import (
	"context"
	"fmt"
	"io"
	"strings"
)

func systemUPSUsage(prog string) string {
	// ref: d30694f71213
	return fmt.Sprintf(`Usage:
  %[1]s system ups [flags]
  %[1]s system ups --restore [flags]
  %[1]s system ups --password-stdin [flags]

Shows the battery state read from the NUT server. Configure it with the
ups.* runtime settings.

Flags:
  --restore               start everything the ordered stop is holding
  --password-stdin        read the NUT password from stdin and store it
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read
  --json                  print the result as JSON to stdout, nothing else
  -h, --help              show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// runSystemUPS implements "system ups".
func runSystemUPS(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "system ups"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var restore, passwordStdin bool
	fs.BoolVar(&restore, "restore", false, "start everything the ordered stop is holding")
	fs.BoolVar(&passwordStdin, "password-stdin", false, "read the NUT password from stdin and store it")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, systemUPSUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	if passwordStdin {
		b, err := io.ReadAll(io.LimitReader(stdin, 4096))
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: read password: %w", label, err))
		}
		if err := client.SetUPSPassword(ctx, strings.TrimRight(string(b), "\r\n")); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
	}
	if restore {
		if err := client.RestoreUPS(ctx); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
	}
	res, err := client.GetUPS(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		_, _ = fmt.Fprintf(stdout, "ups: %s", res.Phase)
		if res.Status != "" {
			_, _ = fmt.Fprintf(stdout, " (%s)", res.Status)
		}
		if res.ChargePercent != nil {
			_, _ = fmt.Fprintf(stdout, ", charge %d%%", *res.ChargePercent)
		}
		_, _ = fmt.Fprintln(stdout)
		if res.Error != "" {
			_, _ = fmt.Fprintf(stdout, "  error: %s\n", res.Error)
		}
		for _, s := range res.Stopped {
			_, _ = fmt.Fprintf(stdout, "  held stopped: %s\n", s)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
