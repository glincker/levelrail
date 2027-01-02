package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
)

func webhookDeliveriesUsage(prog string) string {
	// ref: 8df47654110e
	return fmt.Sprintf(`Usage:
  %[1]s webhooks deliveries list <target-id> [--limit N] [flags]   recent attempts for an event or bucket webhook
  %[1]s webhooks deliveries show <attempt-id> [flags]              one attempt: status, duration, error, payload digest
  %[1]s webhooks deliveries redeliver <attempt-id> [flags]         re-send the retained payload with a fresh signature
`, prog)
}

// runWebhooks handles "webhooks ...", the outbound attempt log across webhook families.
func runWebhooks(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || args[0] != "deliveries" {
		if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
			_, _ = fmt.Fprint(stdout, webhookDeliveriesUsage(prog))
			return exitOK
		}
		_, _ = fmt.Fprint(stderr, webhookDeliveriesUsage(prog))
		return exitUsage
	}
	if len(args) < 2 {
		_, _ = fmt.Fprint(stderr, webhookDeliveriesUsage(prog))
		return exitUsage
	}
	args = args[1:]
	rest := args[1:]
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, webhookDeliveriesUsage(prog))
		return exitOK
	case "list":
		return runWebhookDeliveriesList(prog, rest, stdout, stderr, lookupEnv)
	case "show":
		return runWebhookDeliveriesShow(prog, rest, stdout, stderr, lookupEnv)
	case "redeliver":
		return runWebhookDeliveriesRedeliver(prog, rest, stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown webhooks deliveries subcommand %q\n\n%s", prog, args[0], webhookDeliveriesUsage(prog))
	return exitUsage
}

func runWebhookDeliveriesList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var limit int
	c, code, ok := parseCLICall(prog, "webhooks deliveries list", webhookDeliveriesUsage(prog)+commonFlagsHelp, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.IntVar(&limit, "limit", 50, "most recent attempts to show (1 to 200)")
	})
	if !ok {
		return code
	}
	target, ok := requireOneArg(c.fs, stderr, prog, "webhooks deliveries list", "target id")
	if !ok {
		return exitUsage
	}
	rows, err := c.client.ListWebhookAttempts(context.Background(), target, limit)
	if err != nil {
		return c.fail(fmt.Errorf("list webhook deliveries for %q: %w", target, err))
	}
	return c.render(rows, func() {
		if len(rows) == 0 {
			_, _ = fmt.Fprintln(stdout, "no attempts logged")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tEVENT\tATTEMPT\tHTTP\tMS\tWHEN\tERROR")
		for _, d := range rows {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%d\t%s\t%s\n", d.ID, d.Event, d.Attempt, d.StatusCode, d.DurationMS, d.CreatedAt, orDash(d.Error))
		}
		_ = tw.Flush()
	})
}

func runWebhookDeliveriesShow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, id, code, ok := eventWebhookIDCall(prog, "webhooks deliveries show", "attempt id", args, stdout, stderr, lookupEnv)
	if !ok {
		return code
	}
	d, err := c.client.GetWebhookAttempt(context.Background(), id)
	if err != nil {
		return c.fail(fmt.Errorf("show webhook delivery %q: %w", id, err))
	}
	return c.render(d, func() {
		_, _ = fmt.Fprintf(stdout, "id:       %s\ntarget:   %s (%s)\nevent:    %s\nattempt:  %d\nhttp:     %d\nduration: %d ms\nerror:    %s\npayload:  %d bytes, sha256 %s\nwhen:     %s\n",
			d.ID, d.TargetID, d.Kind, d.Event, d.Attempt, d.StatusCode, d.DurationMS, orDash(d.Error), d.PayloadBytes, d.PayloadSHA256, d.CreatedAt)
	})
}

func runWebhookDeliveriesRedeliver(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, id, code, ok := eventWebhookIDCall(prog, "webhooks deliveries redeliver", "attempt id", args, stdout, stderr, lookupEnv)
	if !ok {
		return code
	}
	r, err := c.client.RedeliverWebhook(context.Background(), id)
	if err != nil {
		return c.fail(fmt.Errorf("redeliver webhook delivery %q: %w", id, err))
	}
	return c.render(r, func() { _, _ = fmt.Fprintf(stdout, "delivery %s queued for another attempt\n", r.DeliveryID) })
}
