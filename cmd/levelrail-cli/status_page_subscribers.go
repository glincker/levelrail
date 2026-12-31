package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
)

func statusSubscriberSubs() map[string]apiCmd {
	// ref: ee2828b43460
	return map[string]apiCmd{
		"list":   statusSubscribersListCommand(),
		"export": statusSubscribersExportCommand(),
		"rm":     statusDeleteCommand("subscriber", func(ctx context.Context, c *Client, id string) error { return c.DeleteStatusSubscriber(ctx, id) }),
	}
}

func statusSubscribersListCommand() apiCmd {
	return apiCmd{label: "status-page subscribers list", usage: statusPageUsage,
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			res, err := c.ListStatusSubscribers(ctx)
			return res, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "%d confirmed, %d pending\n", res.Confirmed, res.Pending)
				tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "ID\tSTATUS\tEMAIL")
				for _, s := range res.Subscribers {
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", s.ID, s.Status, s.Email)
				}
				_ = tw.Flush()
			}, err
		}}
}

func statusSubscribersExportCommand() apiCmd {
	return apiCmd{label: "status-page subscribers export", usage: statusPageUsage,
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			res, err := c.ListStatusSubscribers(ctx)
			if err != nil {
				return nil, nil, err
			}
			data, err := c.ExportStatusSubscribersCSV(ctx)
			return res, func(w io.Writer) { _, _ = w.Write(data) }, err
		}}
}
