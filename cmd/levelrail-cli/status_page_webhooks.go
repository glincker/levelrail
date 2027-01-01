package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/fielddesc"
)

func statusWebhookSubs() map[string]apiCmd {
	return map[string]apiCmd{
		"list":       statusWebhooksListCommand(),
		"add":        statusWebhookAddCommand(),
		"rotate":     statusWebhookActionCommand("rotate", "signing secret rotated, the new secret is shown once"),
		"pause":      statusWebhookActionCommand("pause", "paused, no events are sent"),
		"resume":     statusWebhookActionCommand("resume", "resumed"),
		"delete":     statusDeleteCommand("webhook", func(ctx context.Context, c *Client, id string) error { return c.DeleteStatusWebhook(ctx, id) }),
		"test":       statusWebhookTestCommand(),
		"missed":     statusWebhookMissedCommand(),
		"resend":     statusWebhookResendCommand(),
		"deliveries": statusWebhookDeliveriesCommand(),
	}
}

func statusWebhooksListCommand() apiCmd {
	return apiCmd{label: "status-page webhooks list", usage: statusPageUsage,
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			list, err := c.ListStatusWebhooks(ctx)
			return list, func(w io.Writer) {
				tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "ID\tSTATE\tFAILURES\tLABEL\tURL\tEVENTS\tPAGE")
				for _, h := range list {
					state := "active"
					if h.Paused {
						state = "paused"
					}
					events := "all"
					if len(h.Events) > 0 {
						events = strings.Join(h.Events, ",")
					}
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\t%s\t%s\n", h.ID, state, h.ConsecutiveFailures, orDash(h.Label), h.URL, events, orDash(h.PageID))
				}
				_ = tw.Flush()
			}, err
		}}
}

func statusWebhookAddCommand() apiCmd {
	var descFlags map[string]*string
	var page *string
	return apiCmd{label: "status-page webhooks add", usage: statusPageUsage,
		setup: func(fs *flag.FlagSet) {
			descFlags = registerDescriptorFlags(fs, fielddesc.StatusWebhook)
			page = fs.String("page", "", "extra status page id or slug (default: the main page)")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			url, label := *descFlags["url"], *descFlags["label"]
			if url == "" {
				return nil, nil, newValidationError("--url is required")
			}
			var events []string
			if v := *descFlags["event"]; v != "" {
				events = strings.Split(v, ",")
			}
			hook := apiclientWebhook(url, label, events)
			if *page != "" {
				p, err := findStatusSubPage(ctx, c, *page)
				if err != nil {
					return nil, nil, err
				}
				hook.PageID = p.ID
			}
			h, err := c.CreateStatusWebhook(ctx, hook)
			return h, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "webhook %s added\nsigning secret (shown once): %s\n", h.ID, h.SigningSecret)
			}, err
		}}
}

func statusWebhookActionCommand(action, done string) apiCmd {
	return apiCmd{label: "status-page webhooks " + action, usage: statusPageUsage, args: 1,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			h, err := c.StatusWebhookAction(ctx, pos[0], action)
			return h, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "webhook %s: %s\n", h.ID, done)
				if h.SigningSecret != "" {
					_, _ = fmt.Fprintf(w, "signing secret (shown once): %s\n", h.SigningSecret)
				}
			}, err
		}}
}

func statusWebhookTestCommand() apiCmd {
	return apiCmd{label: "status-page webhooks test", usage: statusPageUsage, args: 1,
		failed: func(data any) bool {
			r, ok := data.(apiclient.StatusWebhookTest)
			return ok && !r.Delivered
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			r, err := c.TestStatusWebhook(ctx, pos[0])
			return r, func(w io.Writer) {
				if r.Delivered {
					_, _ = fmt.Fprintf(w, "ping delivered, receiver answered HTTP %d\n", r.StatusCode)
					return
				}
				_, _ = fmt.Fprintf(w, "ping failed: %s\n", r.Error)
			}, err
		}}
}

func apiclientWebhook(url, label string, events []string) apiclient.StatusWebhook {
	return apiclient.StatusWebhook{URL: url, Label: label, Events: events}
}

func printWebhookBacklog(w io.Writer, title string, items []apiclient.WebhookBacklogItem) {
	_, _ = fmt.Fprintf(w, "%s: %d\n", title, len(items))
	tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
	for _, it := range items {
		_, _ = fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", it.ID, it.CreatedAt.Format(time.RFC3339), it.EventType, orDash(it.Subject))
	}
	_ = tw.Flush()
}

func statusWebhookMissedCommand() apiCmd {
	return apiCmd{label: "status-page webhooks missed", usage: statusPageUsage, args: 1,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			b, err := c.StatusWebhookBacklog(ctx, pos[0])
			return b, func(w io.Writer) {
				printWebhookBacklog(w, "missed while paused", b.Missed)
				printWebhookBacklog(w, "failed", b.Failed)
				if b.Capped {
					_, _ = fmt.Fprintln(w, "the list is full, older missed events were dropped")
				}
				_, _ = fmt.Fprintln(w, "events missed before this version was installed cannot be listed")
			}, err
		}}
}

func statusWebhookResendCommand() apiCmd {
	var failed, latest, skip, yes *bool
	return apiCmd{label: "status-page webhooks resend", usage: statusPageUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			failed = fs.Bool("failed", false, "resend failed events instead of the ones missed while paused")
			latest = fs.Bool("latest", false, "send only the newest event of each incident")
			skip = fs.Bool("skip", false, "mark the events as not to be sent")
			yes = fs.Bool("yes", false, "do it; without this the events are only listed")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if *latest && *skip {
				return nil, nil, newValidationError("use --latest or --skip, not both")
			}
			b, err := c.StatusWebhookBacklog(ctx, pos[0])
			if err != nil {
				return nil, nil, err
			}
			items := b.Missed
			if *failed {
				items = b.Failed
			}
			if !*yes || len(items) == 0 {
				return items, func(w io.Writer) {
					printWebhookBacklog(w, "events", items)
					if len(items) > 0 {
						_, _ = fmt.Fprintln(w, "nothing was sent, add --yes to apply")
					}
				}, nil
			}
			action := "send"
			switch {
			case *latest:
				action = "latest"
			case *skip:
				action = "skip"
			}
			ids := make([]string, 0, len(items))
			for _, it := range items {
				ids = append(ids, it.ID)
			}
			res, err := c.CatchUpStatusWebhook(ctx, pos[0], action, ids)
			return res, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "queued %d, skipped %d, left out as unpublished %d\n", res.Queued, res.Skipped, res.Unpublished)
			}, err
		}}
}

func statusWebhookDeliveriesCommand() apiCmd {
	return apiCmd{label: "status-page webhooks deliveries", usage: statusPageUsage, args: 1,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			list, err := c.ListStatusWebhookDeliveries(ctx, pos[0])
			return list, func(w io.Writer) { printStatusWebhookDeliveries(w, pos[0], list) }, err
		}}
}

func printStatusWebhookDeliveries(w io.Writer, id string, list []apiclient.StatusWebhookDelivery) {
	if len(list) == 0 {
		_, _ = fmt.Fprintln(w, "no recorded deliveries")
		return
	}
	failed := false
	tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "TIME\tEVENT\tSTATE\tATTEMPTS\tHTTP\tERROR")
	for _, d := range list {
		failed = failed || d.State == "failed"
		code := "-"
		if d.StatusCode > 0 {
			code = strconv.Itoa(d.StatusCode)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\n", d.CreatedAt.Format(time.RFC3339), d.EventType, d.State, d.Attempts, code, orDash(d.LastError))
	}
	_ = tw.Flush()
	if failed {
		printNext(w, nextCommand(normalizeProg(os.Args[0]), "status-page", "webhooks", "resend", id, "--failed"))
	}
}
