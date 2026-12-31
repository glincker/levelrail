package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
)

func runChannelsDeliveries(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && args[0] == "retry" {
		return runChannelsDeliveriesRetry(prog, args[1:], stdout, stderr, lookupEnv)
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "channels deliveries", "print deliveries as a JSON array to stdout and nothing else", stderr)
	var limit int
	var failing bool
	fs.BoolVar(&failing, "failing", false, "show only failed deliveries")
	fs.IntVar(&limit, "limit", 0, "max rows to return (default: the server's own default)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, channelsDeliveriesUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "channels deliveries", "channel id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	deliveries, err := client.ListNotificationDeliveries(context.Background(), id, limit)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list notification deliveries for channel %q: %w", id, err))
	}

	if failing {
		kept := deliveries[:0]
		for _, d := range deliveries {
			if !d.Success {
				kept = append(kept, d)
			}
		}
		deliveries = kept
	}

	return writeResult(stdout, stderr, of, deliveries, func() {
		printNotificationDeliveriesTable(stdout, deliveries)
		done := deliveredByRetry(deliveries)
		for _, d := range deliveries {
			// A held alert was never sent, so the server refuses to resend it.
			if !d.Success && d.Trigger != "alert-held" && !done[deliveryEvent(d)] {
				printNext(stderr, nextCommand(prog, "channels", "deliveries", "retry", id, d.ID))
				break
			}
		}
	})
}

func printNotificationDeliveriesTable(out io.Writer, deliveries []notificationDeliveryResource) {
	if len(deliveries) == 0 {
		_, _ = fmt.Fprintln(out, "no recorded deliveries")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tTIME\tTRIGGER\tSTATUS\tERROR")
	for _, d := range deliveries {
		status := "ok"
		if !d.Success {
			status = "failed"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", d.ID, d.CreatedAt, d.Trigger, status, d.Error)
	}
	_ = tw.Flush()
}

func channelsDeliveriesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s channels deliveries <id> [flags]
  %[1]s channels deliveries retry <channel> <delivery> [flags]
  %[1]s channels deliveries retry <channel> --failed [flags]

Lists a channel's recorded send history (deploy outcomes, alert rules,
and test sends), newest first.

Flags:
  --limit int             max rows to return (default: the server's own default)
  --failing               show only failed deliveries
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print deliveries as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// retryScanLimit asks for every delivery the server will search on retry; it caps this itself.
const retryScanLimit = 200

func runChannelsDeliveriesRetry(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "channels deliveries retry", "print the result as JSON to stdout and nothing else", stderr)
	var failed bool
	fs.BoolVar(&failed, "failed", false, "send each failed delivery no retry has delivered again, oldest first")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %[1]s channels deliveries retry <channel> <delivery> [flags]\n  %[1]s channels deliveries retry <channel> --failed [flags]\n\nSends a failed delivery again. --failed covers the newest %[2]d deliveries; one that\na later retry already delivered is skipped, though it stays listed as failed.\n\nFlags:\n", prog, retryScanLimit))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	want, label := 2, "a channel id and a delivery id"
	if failed {
		want, label = 1, "a channel id"
	}
	pos, ok := requireArgs(fs, stderr, prog, "channels deliveries retry", label, want)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if failed {
		return retryFailedDeliveries(context.Background(), client, pos[0], stdout, stderr, jsonOut, of)
	}
	if err := client.RetryNotificationDelivery(context.Background(), pos[0], pos[1]); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("retry delivery %q: %w", pos[1], err))
	}
	res := map[string]string{"channel_id": pos[0], "delivery_id": pos[1], "status": "sent"}
	return writeResult(stdout, stderr, of, res, func() { _, _ = fmt.Fprintf(stdout, "delivery %s sent again\n", pos[1]) })
}

// deliveryEvent is the id of the original send a delivery row belongs to.
func deliveryEvent(d notificationDeliveryResource) string {
	if d.RetryOf != "" {
		return d.RetryOf
	}
	return d.ID
}

// deliveredByRetry lists the events a retry has already delivered.
func deliveredByRetry(deliveries []notificationDeliveryResource) map[string]bool {
	done := map[string]bool{}
	for _, d := range deliveries {
		if d.Success && d.RetryOf != "" {
			done[d.RetryOf] = true
		}
	}
	return done
}

type retryFailedResult struct {
	ChannelID string `json:"channel_id"`
	Sent      int    `json:"sent"`
	Failed    int    `json:"failed"`
}

func retryFailedDeliveries(ctx context.Context, client *Client, channel string, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	deliveries, err := client.ListNotificationDeliveries(ctx, channel, retryScanLimit)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list notification deliveries for channel %q: %w", channel, err))
	}
	res := retryFailedResult{ChannelID: channel}
	// An event is sent at most once per run.
	done := deliveredByRetry(deliveries)
	// Oldest first: each retry records a new row, which pushes the oldest out of the server's search.
	for i := len(deliveries) - 1; i >= 0; i-- {
		d := deliveries[i]
		if d.Success || d.Trigger == "alert-held" {
			continue
		}
		event := deliveryEvent(d)
		if done[event] {
			continue
		}
		done[event] = true
		if err := client.RetryNotificationDelivery(ctx, channel, d.ID); err != nil {
			res.Failed++
			_, _ = fmt.Fprintf(stderr, "delivery %s failed again: %v\n", d.ID, err)
			continue
		}
		res.Sent++
	}
	return partialExit(writeResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%d sent again, %d failed again\n", res.Sent, res.Failed)
	}), res.Failed)
}
