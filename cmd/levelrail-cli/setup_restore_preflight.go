package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const restorePreflightPath = "/api/v1/setup/restore-preflight"

// runSetupRestorePreflight is the CLI face of the "I am restoring a lost
// server" setup step. Secrets come from env, a file or a prompt, never flags.
func runSetupRestorePreflight(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 3fc4305dcd27
	fs := flag.NewFlagSet(prog+" setup restore-preflight", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var req apiclient.RestorePreflightRequest
	fs.StringVar(&req.Endpoint, "endpoint", "", "S3 compatible endpoint URL (empty for AWS)")
	fs.StringVar(&req.Region, "region", "", "S3 region")
	fs.StringVar(&req.Bucket, "bucket", "", "bucket holding the backups (required)")
	fs.StringVar(&req.Prefix, "prefix", "", "key prefix (default cp-backups/)")
	fs.BoolVar(&req.PathStyle, "path-style", false, "use path-style addressing")
	identityFile := fs.String("identity", "", "age identity file (required)")
	apiURL := fs.String("api-url", "", "control plane base URL (default: "+apiURLEnvHelp+" env var, then "+defaultAPIURL+")")
	profile := fs.String("profile", "", "credentials profile (overrides "+envProfile+")")
	jsonOut := fs.Bool("json", false, "print the result as JSON to stdout and nothing else")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s setup restore-preflight --bucket B --identity FILE [flags]\n\nBefore the first admin exists, lists restorable control plane backups and checks that the identity opens the newest one. Reads only; it restores nothing. Set %s, AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY.\n\nFlags:\n", prog, envSetupToken)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	req.SetupToken = firstEnv(lookupEnv, envSetupToken)
	req.AccessKeyID = firstEnv(lookupEnv, "AWS_ACCESS_KEY_ID")
	req.SecretAccessKey = firstEnv(lookupEnv, "AWS_SECRET_ACCESS_KEY")
	if req.Bucket == "" || *identityFile == "" || req.AccessKeyID == "" || req.SecretAccessKey == "" {
		return reportError(stdout, stderr, *jsonOut, newValidationError("--bucket, --identity, AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY are required"))
	}
	identity, err := os.ReadFile(*identityFile) //nolint:gosec // operator-supplied identity path
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, fmt.Errorf("read identity file: %w", err))
	}
	req.Identity = string(identity)
	if req.SetupToken == "" {
		if !stdinIsTerminal() {
			return reportError(stdout, stderr, *jsonOut, newValidationError("set %s, or run in a terminal to be prompted", envSetupToken))
		}
		if req.SetupToken, err = promptSecret(stderr, "Setup token (from \"setup-token\" on the server): "); err != nil {
			return reportError(stdout, stderr, *jsonOut, err)
		}
	}
	client, err := newAuthSessionClient(resolveAPIURL(*apiURL, lookupEnv, prog, resolveProfile(*profile, lookupEnv)))
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, err)
	}
	client.hc.Timeout = 2 * time.Minute
	var res apiclient.RestorePreflightResult
	if err := client.do(context.Background(), "POST", restorePreflightPath, req, &res); err != nil {
		return reportError(stdout, stderr, *jsonOut, fmt.Errorf("restore preflight: %w", err))
	}
	if *jsonOut {
		if err := json.NewEncoder(stdout).Encode(res); err != nil {
			return reportError(stdout, stderr, true, err)
		}
		return exitOK
	}
	printRestorePreflight(stdout, res)
	return exitOK
}

func printRestorePreflight(w io.Writer, res apiclient.RestorePreflightResult) {
	_, _ = fmt.Fprintf(w, "%d complete backup(s) found; identity check on the newest: %s\n", res.Total, res.KeyCheck)
	if res.Truncated {
		_, _ = fmt.Fprintln(w, "warning: the listing was cut off, newer backups may be missing; narrow --prefix to one install")
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "CREATED\tAGE\tSIZE\tSCHEMA\tKEY")
	for _, s := range res.Snapshots {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\n", s.CreatedAt.Format(time.RFC3339), (time.Duration(s.AgeSeconds) * time.Second).String(), s.SizeBytes, s.Schema, s.Key)
	}
	_ = tw.Flush()
	if res.Command != "" {
		_, _ = fmt.Fprintf(w, "\nNothing was restored. Stop the control plane, then run on the server (add --dry-run first):\n%s\n", res.Command)
	}
}
