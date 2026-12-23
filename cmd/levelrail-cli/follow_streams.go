package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/glincker/levelrail/internal/apiclient"
)

// errStreamDone ends a stream once its closing message arrived.
var errStreamDone = errors.New("stream finished")

// interruptContext is canceled by Ctrl-C or SIGTERM so a follow ends without an error line.
func interruptContext() (context.Context, context.CancelFunc) {
	// ref: 7b5da398c142
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// streamEnded tells a normal end (done message, Ctrl-C) from a real failure.
func streamEnded(err error) bool {
	return err == nil || errors.Is(err, errStreamDone) || errors.Is(err, context.Canceled)
}

// followDomainDiagnose prints each check as the server finishes it, then the report.
func followDomainDiagnose(ctx context.Context, client *Client, domain string, jsonOut bool, stdout io.Writer) (apiclient.DomainDoctorReport, bool, error) {
	var report apiclient.DomainDoctorReport
	got := false
	err := client.StreamDomainDiagnose(ctx, domain, func(ev apiclient.DomainDiagnoseEvent) error {
		if jsonOut {
			if err := writeJSONLine(stdout, ev); err != nil {
				return err
			}
		}
		switch {
		case ev.Type == apiclient.DiagnoseEventCheck && ev.Check != nil:
			if !jsonOut {
				_, _ = fmt.Fprintf(stdout, "[%s] %s\n", ev.Check.State, ev.Check.Title)
			}
		case ev.Type == apiclient.DiagnoseEventDone && ev.Report != nil:
			report, got = *ev.Report, true
			return errStreamDone
		}
		return nil
	})
	if !streamEnded(err) {
		return report, got, fmt.Errorf("stream diagnosis of %q: %w", domain, err)
	}
	return report, got, nil
}

// followGoLive prints every checklist the server sends until the domain is live or the stream closes.
func followGoLive(ctx context.Context, client *Client, app, domain string, jsonOut bool, stdout io.Writer) (live bool, err error) {
	err = client.StreamGoLive(ctx, app, domain, func(ev apiclient.GoLiveStreamEvent) error {
		if jsonOut {
			if werr := writeJSONLine(stdout, ev); werr != nil {
				return werr
			}
		}
		switch {
		case ev.Type == apiclient.GoLiveEventChecklist && ev.Checklist != nil:
			if !jsonOut {
				printChecklist(stdout, *ev.Checklist)
				_, _ = fmt.Fprintln(stdout)
			}
		case ev.Type == apiclient.GoLiveEventDone:
			live = ev.Reason == checklistLive
			if !jsonOut && ev.Reason != "" && !live {
				_, _ = fmt.Fprintf(stdout, "stopped: %s\n", ev.Reason)
			}
			return errStreamDone
		}
		return nil
	})
	if !streamEnded(err) {
		return false, fmt.Errorf("stream go live for %q: %w", app, err)
	}
	return live, nil
}

// runDatabasesProvisionStream implements "databases provision-stream <name>".
func runDatabasesProvisionStream(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases provision-stream", "print one JSON object per progress update instead of text", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, databasesProvisionStreamUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, _, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "databases provision-stream", "a database name", 1)
	if !ok {
		return exitUsage
	}
	name := rest[0]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx, stop := interruptContext()
	defer stop()

	status := ""
	err := client.StreamDatabaseProvision(ctx, name, func(a apiclient.ProvisionAttemptResource) error {
		status = a.Status
		if jsonOut {
			return writeJSONLine(stdout, a)
		}
		printProvisionAttempt(stdout, a)
		return nil
	})
	if !streamEnded(err) {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("stream provisioning of %q: %w", name, err))
	}
	if status == "failed" {
		return exitAPIError
	}
	return exitOK
}

func databasesProvisionStreamUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s databases provision-stream <name> [flags]

Follows a new database's provisioning live, the same feed the dashboard
shows. Every change prints the attempt with its steps. It ends when the
database is ready (exit 0), when the stream closes on a failed attempt
(exit 1) or on Ctrl-C. For a one time read use "databases get".

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print one JSON object per progress update
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
