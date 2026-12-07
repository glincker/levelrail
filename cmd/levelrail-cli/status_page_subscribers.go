package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"text/tabwriter"
	"time"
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
				tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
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
			return res, func(w io.Writer) {
				cw := csv.NewWriter(w)
				_ = cw.Write([]string{"email", "status", "created_at", "confirmed_at"})
				for _, s := range res.Subscribers {
					confirmed := ""
					if s.ConfirmedAt != nil {
						confirmed = s.ConfirmedAt.Format(time.RFC3339)
					}
					_ = cw.Write([]string{csvCell(s.Email), s.Status, s.CreatedAt.Format(time.RFC3339), confirmed})
				}
				cw.Flush()
			}, err
		}}
}

// csvCell keeps a spreadsheet from running an address that starts with a formula character.
func csvCell(v string) string {
	if v != "" && (v[0] == '=' || v[0] == '+' || v[0] == '-' || v[0] == '@' || v[0] == '\t' || v[0] == '\r') {
		return "'" + v
	}
	return v
}
