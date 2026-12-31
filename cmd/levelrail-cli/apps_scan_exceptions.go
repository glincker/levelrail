package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/apiclient"
)

// scanNow is a var so tests can pin the clock the expiry check uses.
var scanNow = time.Now

var daysSuffix = regexp.MustCompile(`^(\d+)d$`)

func appsScanExceptionsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps scan exceptions list <app>
  %[1]s apps scan exceptions add <app> --cve ID --owner NAME --reason TEXT --expires DATE|DURATION
  %[1]s apps scan exceptions remove <app> <id> [--yes]
  %[1]s apps scan exceptions import <app> <file> --owner NAME --expires DATE|DURATION [--reason TEXT]
  %[1]s apps scan exceptions export <app> [--status S]   OpenVEX document of the accepted findings

An exception lets one known vulnerability pass the scan gate of one app until it
expires. Every exception needs an owner, a reason and an expiry (a date such as
2026-12-31, a timestamp such as 2026-12-31T10:00:00Z, or a duration such as 30d or 720h).
The server caps how far out an expiry may be and refuses a longer one.
%[2]s`, prog, commonFlagsHelp)
}

// asciiOnly keeps printable ASCII so server text cannot smuggle escapes or look-alike characters into a terminal.
func asciiOnly(s string) string {
	return strings.Map(func(r rune) rune {
		if r > unicode.MaxASCII || !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, sanitizeServerText(s))
}

func clip(s string, n int) string {
	s = asciiOnly(s)
	if len(s) <= n {
		return s
	}
	return s[:n-3] + "..."
}

// parseScanExpiry turns a date, an RFC 3339 time or a duration into an instant and refuses one that is already past.
func parseScanExpiry(raw string, now time.Time) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	var at time.Time
	switch {
	case raw == "":
		return at, newValidationError("--expires is required: a date such as 2026-12-31 or a duration such as 30d")
	case daysSuffix.MatchString(raw):
		n, _ := strconv.Atoi(daysSuffix.FindStringSubmatch(raw)[1])
		at = now.Add(time.Duration(n) * 24 * time.Hour)
	default:
		if d, err := time.ParseDuration(raw); err == nil {
			at = now.Add(d)
		} else if t, err := time.Parse(time.RFC3339, raw); err == nil {
			at = t
		} else if t, err := time.Parse("2006-01-02", raw); err == nil {
			at = t.Add(24*time.Hour - time.Second)
		} else {
			return at, newValidationError("--expires %q is not a date (2026-12-31), a timestamp (2026-12-31T10:00:00Z) or a duration (30d, 720h)", raw)
		}
	}
	if !at.After(now) {
		return at, newValidationError("--expires %q is in the past: an exception must expire in the future", raw)
	}
	return at.UTC(), nil
}

func runAppsScanExceptions(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsScanExceptionsUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsScanExceptionsUsage(prog))
		return exitOK
	case "list", "ls":
		return runScanExceptionsList(prog, args[1:], stdout, stderr, lookupEnv)
	case "add":
		return runScanExceptionsAdd(prog, args[1:], stdout, stderr, lookupEnv)
	case "remove", "rm":
		return runScanExceptionsRemove(prog, args[1:], stdout, stderr, lookupEnv)
	case "import":
		return runScanExceptionsImport(prog, args[1:], stdout, stderr, lookupEnv)
	case "export":
		return runScanExceptionsExport(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps scan exceptions subcommand %q\n\n%s", prog, args[0], appsScanExceptionsUsage(prog))
		return exitUsage
	}
}

func runScanExceptionsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "apps scan exceptions list", appsScanExceptionsUsage(prog), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	if len(c.fs.Args()) != 1 {
		return c.invalid("expected exactly one app name")
	}
	res, err := c.client.ListScanExceptions(context.Background(), c.fs.Arg(0))
	if err != nil {
		return c.fail(fmt.Errorf("apps scan exceptions list for %q: %w", c.fs.Arg(0), err))
	}
	return c.render(res, func() { printScanExceptions(stdout, res) })
}

func printScanExceptions(out io.Writer, l apiclient.ScanExceptionList) {
	if len(l.Exceptions) == 0 {
		_, _ = fmt.Fprintf(out, "no exceptions (the server allows an expiry up to %d days out)\n", l.MaxDays)
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tCVE\tOWNER\tEXPIRES\tSTATE")
	for _, e := range l.Exceptions {
		state := "live"
		if e.Expired {
			state = "EXPIRED"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", clip(e.ID, 12), clip(e.VulnID, 18), clip(e.Owner, 14), e.ExpiresAt.UTC().Format("2006-01-02"), state)
	}
	_ = tw.Flush()
	for _, e := range l.Exceptions {
		_, _ = fmt.Fprintf(out, "  %s: %s\n", clip(e.VulnID, 18), clip(e.Reason, 60))
	}
	_, _ = fmt.Fprintf(out, "max expiry: %d days\n", l.MaxDays)
}

func runScanExceptionsAdd(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var cve, owner, reason, expires string
	c, code, ok := parseCLICall(prog, "apps scan exceptions add", appsScanExceptionsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&cve, "cve", "", "vulnerability id to allow, such as CVE-2026-1234 (required)")
		fs.StringVar(&owner, "owner", "", "who answers for this exception (required)")
		fs.StringVar(&reason, "reason", "", "why it is acceptable (required)")
		fs.StringVar(&expires, "expires", "", "date, timestamp or duration after which the exception lapses (required)")
	})
	if !ok {
		return code
	}
	if len(c.fs.Args()) != 1 {
		return c.invalid("expected exactly one app name")
	}
	var missing []string
	for _, f := range []struct{ name, val string }{{"--cve", cve}, {"--owner", owner}, {"--reason", reason}, {"--expires", expires}} {
		if strings.TrimSpace(f.val) == "" {
			missing = append(missing, f.name)
		}
	}
	if len(missing) > 0 {
		return c.invalid("missing %s: an exception needs a CVE, an owner, a reason and an expiry", strings.Join(missing, ", "))
	}
	at, err := parseScanExpiry(expires, scanNow())
	if err != nil {
		return c.fail(err)
	}
	// One attempt only: a cap refusal from the server is final and shown as is.
	res, err := c.client.CreateScanException(context.Background(), c.fs.Arg(0), apiclient.ScanExceptionRequest{
		VulnID: strings.TrimSpace(cve), Owner: strings.TrimSpace(owner), Reason: strings.TrimSpace(reason), ExpiresAt: at,
	})
	if err != nil {
		return c.fail(fmt.Errorf("apps scan exceptions add for %q: %w", c.fs.Arg(0), err))
	}
	return c.render(res, func() {
		_, _ = fmt.Fprintf(stdout, "added %s for %s: %s until %s (owner %s)\n", clip(res.ID, 24), clip(c.fs.Arg(0), 40), clip(res.VulnID, 24), res.ExpiresAt.UTC().Format("2006-01-02 15:04 MST"), clip(res.Owner, 30))
	})
}

func runScanExceptionsRemove(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var yes bool
	c, code, ok := parseCLICall(prog, "apps scan exceptions remove", appsScanExceptionsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&yes, "yes", false, "skip the confirmation")
	})
	if !ok {
		return code
	}
	if len(c.fs.Args()) != 2 {
		return c.invalid("expected an app name and an exception id")
	}
	app, id := c.fs.Arg(0), c.fs.Arg(1)
	q := fmt.Sprintf("Remove exception %s from %s (the finding blocks the gate again)", clip(id, 40), clip(app, 40))
	if err := confirmAction(stdinSource, stderr, q, yes, "--yes"); err != nil {
		return c.fail(err)
	}
	if err := c.client.DeleteScanException(context.Background(), app, id); err != nil {
		return c.fail(fmt.Errorf("apps scan exceptions remove %q from %q: %w", id, app, err))
	}
	return c.render(map[string]any{"removed": id, "app": app}, func() {
		_, _ = fmt.Fprintf(stdout, "removed %s from %s\n", clip(id, 40), clip(app, 40))
	})
}
