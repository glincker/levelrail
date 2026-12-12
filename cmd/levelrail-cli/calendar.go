package main

import (
	"context"
	"fmt"
	"io"
	"time"
)

func calendarUsage(prog string) string {
	// ref: fddba6be7477
	return fmt.Sprintf(`Usage:
  %[1]s calendar status
  %[1]s calendar create
  %[1]s calendar revoke

A private iCalendar (.ics) link with maintenance windows and certificate expiry dates, for
any calendar app. It shows what your account can see. create prints the link once and
replaces the earlier one. The link is a secret: anyone who has it can read the feed.
A link created with an API token stops working when that token is revoked or expires.
`, prog)
}

func runCalendar(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return dispatchSub(prog, "calendar", calendarUsage, calendarCommands(), args, stdout, stderr, lookupEnv)
}

func calendarCommands() map[string]apiCmd {
	return map[string]apiCmd{
		"status": {label: "calendar status", usage: calendarUsage, run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			s, err := c.CalendarFeed(ctx)
			return s, func(w io.Writer) {
				if !s.Active || s.CreatedAt == nil {
					_, _ = fmt.Fprintln(w, "no calendar feed link")
					return
				}
				_, _ = fmt.Fprintf(w, "calendar feed link active since %s\n", s.CreatedAt.Format(time.RFC3339))
			}, err
		}},
		"create": {label: "calendar create", usage: calendarUsage, run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			made, err := c.CreateCalendarFeed(ctx)
			return made, func(w io.Writer) {
				link := made.URL
				if link == "" {
					link = made.Path + " (add your dashboard address in front)"
				}
				_, _ = fmt.Fprintf(w, "calendar feed link, shown once:\n%s\n", link)
			}, err
		}},
		"revoke": {label: "calendar revoke", usage: calendarUsage, run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			err := c.RevokeCalendarFeed(ctx)
			return map[string]bool{"revoked": err == nil}, func(w io.Writer) { _, _ = fmt.Fprintln(w, "calendar feed link revoked") }, err
		}},
	}
}
