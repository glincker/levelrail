package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func storageBucketWebhooksUsage(prog string) string {
	// ref: 94af672ac8c2
	return fmt.Sprintf(`Usage:
  %[1]s storage buckets webhooks list <bucket-id>
  %[1]s storage buckets webhooks add <bucket-id> --url URL [--event object.created|object.deleted ...] [--prefix P]
  %[1]s storage buckets webhooks remove <bucket-id> <webhook-id>
  %[1]s storage buckets webhooks deliveries <bucket-id> <webhook-id>
  %[1]s storage buckets webhooks resend <bucket-id> <webhook-id> [--yes]   queue failed deliveries again

Each event is a signed JSON POST (header X-Signature, HMAC-SHA256 over timestamp, a dot and the body)
and is retried with growing delays. Without --event a webhook gets both event types;
--prefix limits it to keys that start with it. The signing secret is shown once, on add.
%[2]s`, prog, commonFlagsHelp)
}

func storageBucketWebhookSubs() map[string]apiCmd {
	return map[string]apiCmd{
		"list":       bucketWebhooksListCommand(),
		"add":        bucketWebhooksAddCommand(),
		"remove":     bucketWebhooksRemoveCommand(),
		"deliveries": bucketWebhooksDeliveriesCommand(),
		"resend":     bucketWebhooksResendCommand(),
	}
}

func bucketWebhooksListCommand() apiCmd {
	return apiCmd{label: "storage buckets webhooks list", usage: storageBucketWebhooksUsage, args: 1,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			list, err := c.ListBucketWebhooks(ctx, pos[0])
			return list, func(w io.Writer) {
				tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "ID\tEVENTS\tPREFIX\tURL")
				for _, h := range list {
					events := "all"
					if len(h.Events) > 0 {
						events = strings.Join(h.Events, ",")
					}
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", h.ID, events, orDash(h.Prefix), h.URL)
				}
				_ = tw.Flush()
			}, err
		}}
}

func bucketWebhooksAddCommand() apiCmd {
	var url, prefix string
	var events stringList
	return apiCmd{label: "storage buckets webhooks add", usage: storageBucketWebhooksUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&url, "url", "", "receiver URL, https unless the server allows http")
			fs.Var(&events, "event", "object.created or object.deleted, repeatable; default both")
			fs.StringVar(&prefix, "prefix", "", "only keys starting with this")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if url == "" {
				return nil, nil, newValidationError("--url is required")
			}
			h, err := c.CreateBucketWebhook(ctx, pos[0], apiclient.BucketWebhook{URL: url, Events: events, Prefix: prefix})
			return h, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "webhook %s added\nsigning secret (shown once): %s\n", h.ID, h.SigningSecret)
			}, err
		}}
}

func bucketWebhooksRemoveCommand() apiCmd {
	return apiCmd{label: "storage buckets webhooks remove", usage: storageBucketWebhooksUsage, args: 2,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			err := c.DeleteBucketWebhook(ctx, pos[0], pos[1])
			return map[string]bool{"deleted": err == nil}, func(w io.Writer) { _, _ = fmt.Fprintf(w, "webhook %s removed\n", pos[1]) }, err
		}}
}

func bucketWebhooksResendCommand() apiCmd {
	var yes bool
	return apiCmd{label: "storage buckets webhooks resend", usage: storageBucketWebhooksUsage, args: 2,
		setup: func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "queue without asking") },
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			question := fmt.Sprintf("Send every failed delivery of webhook %s again", pos[1])
			if err := confirmAction(stdinSource, os.Stderr, question, yes, "--yes"); err != nil {
				return nil, nil, err
			}
			res, err := c.ResendFailedBucketWebhook(ctx, pos[0], pos[1])
			return res, func(w io.Writer) { _, _ = fmt.Fprintf(w, "%d failed deliveries queued\n", res.Queued) }, err
		}}
}

func bucketWebhooksDeliveriesCommand() apiCmd {
	return apiCmd{label: "storage buckets webhooks deliveries", usage: storageBucketWebhooksUsage, args: 2,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			list, err := c.ListBucketWebhookDeliveries(ctx, pos[0], pos[1])
			return list, func(w io.Writer) {
				tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "WHEN\tEVENT\tSTATE\tATTEMPTS\tHTTP\tERROR")
				for _, d := range list {
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%s\n", d.CreatedAt.Local().Format(time.DateTime), d.EventType, d.State, d.Attempts, d.StatusCode, orDash(d.LastError))
				}
				_ = tw.Flush()
			}, err
		}}
}
