package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
	"time"
)

// tokenSweepResponse mirrors internal/api's tokenSweepResponse.
type tokenSweepResponse struct {
	DryRun  bool `json:"dry_run"`
	Count   int  `json:"count"`
	Revoked int  `json:"revoked"`
	Items   []struct {
		ID         string     `json:"id"`
		Name       string     `json:"name"`
		CreatedAt  time.Time  `json:"created_at"`
		LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	} `json:"items"`
}

// SweepTokens calls POST /api/v1/tokens/sweep, session only.
func (c *authSessionClient) SweepTokens(ctx context.Context, days int, dryRun bool, confirm *int) (tokenSweepResponse, error) {
	// ref: 60aa4db33e26
	body := struct {
		UnusedDays   int  `json:"unused_days"`
		DryRun       bool `json:"dry_run"`
		ConfirmCount *int `json:"confirm_count,omitempty"`
	}{days, dryRun, confirm}
	var out tokenSweepResponse
	err := c.do(ctx, "POST", "/api/v1/tokens/sweep", body, &out)
	return out, err
}

// runTokensSweep previews idle tokens and revokes them only with --apply.
func runTokensSweep(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, usernameP, passwordP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := sessionFlagSet(prog, "tokens sweep", "print the result as JSON to stdout and nothing else", stderr)
	days := fs.Int("unused-days", 0, "revoke tokens idle for at least this many days")
	apply := fs.Bool("apply", false, "revoke the tokens (default is a preview)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, tokensSweepUsage(prog)) }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	format, ferr := resolveOutputFormat(*jsonOutP, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	if *days < 1 {
		_, _ = fmt.Fprintf(stderr, "%s: --unused-days must be 1 or more\n", prog)
		return exitValidation
	}
	ctx := context.Background()
	client, _, err := loggedInSessionClient(ctx, sessionFlags{*usernameP, *passwordP, *apiURLFlagP, *profileFlagP}, prog, lookupEnv, stdin, stderr)
	if err != nil {
		return reportError(stdout, stderr, *jsonOutP, err)
	}
	res, err := client.SweepTokens(ctx, *days, true, nil)
	if err == nil && *apply && res.Count > 0 {
		n := res.Count
		res, err = client.SweepTokens(ctx, *days, false, &n)
	}
	if err != nil {
		return reportError(stdout, stderr, *jsonOutP, fmt.Errorf("sweep tokens: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, outputFlags{format, *queryFlagP}, res, func() {
		if res.Count == 0 {
			_, _ = fmt.Fprintf(stdout, "no token has been idle for %d days or more\n", *days)
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tNAME\tCREATED\tLAST USED")
		for _, t := range res.Items {
			last := "never"
			if t.LastUsedAt != nil {
				last = t.LastUsedAt.Format("2006-01-02")
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", t.ID, t.Name, t.CreatedAt.Format("2006-01-02"), last)
		}
		_ = tw.Flush()
		if res.DryRun {
			_, _ = fmt.Fprintf(stdout, "%d tokens would be revoked; add --apply to revoke them\n", res.Count)
			return
		}
		_, _ = fmt.Fprintf(stdout, "revoked %d tokens\n", res.Revoked)
	})
}

func tokensSweepUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s tokens sweep --unused-days N [--apply] [flags]

Previews the tokens idle for N days or more (a never-used token counts from
its creation) and revokes them only with --apply. Your own token, agent
sign-ins and platform tokens are never touched. Needs a root sign-in.

Flags:
  --unused-days int   idle days, 1 or more
  --apply             revoke the tokens (default is a preview)
  --username string   admin username (prompted if omitted)
  --password string   admin password (prompted without echo if omitted)
  --api-url string    control plane base URL (default: %[2]s env var, then %[3]s)
  --profile string    named credentials profile to read
  --json              print the result as JSON to stdout, nothing else
  --output string     output format: json, ndjson, yaml, table, wide, text or name
  --query string      JMESPath expression to filter the result before printing
  -h, --help          show this help
`, prog, apiURLEnvHelp, defaultAPIURL)
}
