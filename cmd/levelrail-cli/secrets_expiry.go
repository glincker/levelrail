package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// parseExpiresFlag turns a date (2026-12-31), an RFC3339 time or a duration
// (90d, 12w, 720h) into the RFC3339 string the API takes.
func parseExpiresFlag(raw string, now time.Time) (string, error) {
	// ref: d68be66d13a6
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("--expires needs a date or a duration")
	}
	if _, err := time.Parse(time.RFC3339, raw); err == nil {
		return raw, nil
	}
	if _, err := time.Parse(time.DateOnly, raw); err == nil {
		return raw, nil
	}
	unit := raw[len(raw)-1]
	if n, err := strconv.Atoi(raw[:len(raw)-1]); err == nil && n > 0 && (unit == 'd' || unit == 'w') {
		days := n
		if unit == 'w' {
			days = n * 7
		}
		return now.UTC().AddDate(0, 0, days).Format(time.RFC3339), nil
	}
	if d, err := time.ParseDuration(raw); err == nil && d > 0 {
		return now.UTC().Add(d).Format(time.RFC3339), nil
	}
	return "", fmt.Errorf("--expires %q is not a date (2026-12-31), an RFC3339 time or a duration (90d, 12w, 720h)", raw)
}

func runAppsSecretsExpiry(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps secrets expiry", "print the result as JSON to stdout and nothing else", stderr)
	var expires string
	var clearExpiry bool
	fs.StringVar(&expires, "expires", "", "expiry as a date (2026-12-31), RFC3339 time or duration (90d, 12w)")
	fs.BoolVar(&clearExpiry, "clear", false, "remove the expiry date")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps secrets expiry <name> <key> --expires <date|duration> | --clear [flags]\n\nSets or clears the optional expiry date of a secret. The value is untouched.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps secrets expiry", "an app name and a key", 2)
	if !ok {
		return exitUsage
	}
	if clearExpiry == (expires != "") {
		_, _ = fmt.Fprintf(stderr, "%s: apps secrets expiry needs exactly one of --expires or --clear\n", prog)
		return exitUsage
	}
	value := ""
	if !clearExpiry {
		v, err := parseExpiresFlag(expires, time.Now())
		if err != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("%s", err.Error()))
		}
		value = v
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if err := client.SetSecretExpiry(context.Background(), rest[0], rest[1], value); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set expiry for secret %q on app %q: %w", rest[1], rest[0], err))
	}
	return writeResult(stdout, stderr, of, map[string]any{"app": rest[0], "key": rest[1], "expires_at": value}, func() {
		if clearExpiry {
			_, _ = fmt.Fprintf(stdout, "secret %q on app %q has no expiry\n", rest[1], rest[0])
		} else {
			_, _ = fmt.Fprintf(stdout, "secret %q on app %q expires %s\n", rest[1], rest[0], value)
		}
	})
}

func runSecretsExpiring(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets expiring", "print the report as JSON", stderr)
	var days int
	fs.IntVar(&days, "days", 0, "look ahead this many days (default: the secrets.expiry_warn_days setting)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s secrets expiring [--days N] [flags]\n\nLists app secrets expiring soon or already expired. Names and dates only, never values.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.ExpiringSecrets(context.Background(), days)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("expiring secrets: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printExpiringSecretsHuman(stdout, res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printExpiringSecretsHuman(out io.Writer, res apiclient.ExpiringSecretsResponse) {
	if len(res.Items) == 0 {
		_, _ = fmt.Fprintf(out, "no secrets expire within %d days\n", res.WarnDays)
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "APP\tKEY\tEXPIRES\tLEFT")
	for _, s := range res.Items {
		left := fmt.Sprintf("%dd", s.DaysLeft)
		if s.Expired {
			left = "expired"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", s.App, s.Key, s.ExpiresAt, left)
	}
	_ = tw.Flush()
}
