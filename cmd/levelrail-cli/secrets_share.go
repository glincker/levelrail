package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// secretShareStdin is a variable so tests can feed a value; the value is never echoed back.
var secretShareStdin io.Reader = os.Stdin

const secretShareStdinLimit = 64<<10 + 1

func runSecretsShare(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 3bb71a2d3987
	if len(args) > 0 {
		switch args[0] {
		case "create":
			return runSecretsShareCreate(prog, args[1:], stdout, stderr, lookupEnv)
		case "list":
			return runSecretsShareList(prog, args[1:], stdout, stderr, lookupEnv)
		case "revoke":
			return runSecretsShareRevoke(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s secrets share create [--from-app APP --key KEY | --stdin] [--ttl 24h] [flags]\n  %[1]s secrets share list [flags]\n  %[1]s secrets share revoke ID [flags]\n", prog)
	return exitUsage
}

func runSecretsShareCreate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets share create", "print the result as JSON", stderr)
	var app, key, ttl string
	var fromStdin bool
	fs.StringVar(&app, "from-app", "", "share the value of this app's secret (needs --key and the same access as revealing it)")
	fs.StringVar(&key, "key", "", "the secret key on --from-app")
	fs.BoolVar(&fromStdin, "stdin", false, "read the value to share from standard input")
	fs.StringVar(&ttl, "ttl", "24h", "how long the link lives, such as 6h or 2d (the server caps it)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s secrets share create [--from-app APP --key KEY | --stdin] [--ttl 24h] [flags]\n\nCreates a link. Opening it in a browser only shows when it expires; the recipient POSTs to the same URL to reveal the value once, and then it is deleted. The value is never printed.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fromStdin == (app != "") || (app != "") != (key != "") {
		return reportError(stdout, stderr, jsonOut, newValidationError("give exactly one of --stdin or --from-app with --key"))
	}
	hours, err := parseShareTTLHours(ttl)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s", err.Error()))
	}
	req := apiclient.CreateSecretShareRequest{App: app, Key: key, TTLHours: hours}
	if fromStdin {
		b, rerr := io.ReadAll(io.LimitReader(secretShareStdin, secretShareStdinLimit))
		if rerr != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read value from stdin: %w", rerr))
		}
		req.Value = strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
		if req.Value == "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("stdin was empty, nothing to share"))
		}
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res apiclient.SecretShareCreated
	if app != "" {
		res, err = withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.SecretShareCreated, error) {
			r := req
			r.StepUp = p
			return client.CreateSecretShare(ctx, r)
		})
	} else {
		res, err = client.CreateSecretShare(ctx, req)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create secret share: %w", err))
	}
	link := client.PublicURL(ctx) + res.Path
	view := struct {
		ID        string `json:"id"`
		URL       string `json:"url"`
		ExpiresAt string `json:"expires_at"`
	}{res.ID, link, res.ExpiresAt}
	if err := renderResult(stdout, of.Format, of.Query, view, func() {
		_, _ = fmt.Fprintf(stdout, "%s\nPOST to it reveals the value once, expires %s (id %s)\n", link, res.ExpiresAt, res.ID)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// parseShareTTLHours accepts 36h style durations and whole days such as 2d.
func parseShareTTLHours(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	var d time.Duration
	if n, ok := strings.CutSuffix(raw, "d"); ok {
		var days int
		if _, err := fmt.Sscanf(n, "%d", &days); err != nil || days < 1 {
			return 0, errors.New("--ttl must be a duration such as 6h or 2d")
		}
		d = time.Duration(days) * 24 * time.Hour
	} else {
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed < time.Hour {
			return 0, errors.New("--ttl must be a duration of at least 1h, such as 6h or 2d")
		}
		d = parsed
	}
	return int((d + time.Hour - 1) / time.Hour), nil
}

func runSecretsShareList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets share list", "print the result as JSON", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s secrets share list [flags]\n\nLists your pending shares. Ids and dates only, never values or links.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.ListSecretShares(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list secret shares: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		if len(res.Items) == 0 {
			_, _ = fmt.Fprintln(stdout, "no pending shares")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tSOURCE\tEXPIRES")
		for _, s := range res.Items {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", s.ID, s.Source, s.ExpiresAt)
		}
		_ = tw.Flush()
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runSecretsShareRevoke(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets share revoke", "print the result as JSON", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s secrets share revoke ID [flags]\n\nDeletes one of your pending shares so its link stops working.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, _, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "secrets share revoke", "a share id", 1)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if err := client.RevokeSecretShare(context.Background(), rest[0]); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("revoke secret share %q: %w", rest[0], err))
	}
	_, _ = fmt.Fprintf(stdout, "share %s revoked\n", rest[0])
	return exitOK
}
