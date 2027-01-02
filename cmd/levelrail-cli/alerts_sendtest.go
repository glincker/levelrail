package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// testAlertCommand is "alerts test <app> <rule-id>": one immediate test message through the rule's channel.
func testAlertCommand() apiCmd {
	// ref: 97fbfe6d3ba6
	return apiCmd{
		label: "alerts test",
		usage: alertsUsage,
		args:  2,
		failed: func(data any) bool {
			res, ok := data.(apiclient.AlertTestResult)
			return ok && res.Outcome != "delivered"
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			res, err := c.TestAlertRule(ctx, pos[0], pos[1])
			return res, func(w io.Writer) {
				if res.Reason != "" {
					_, _ = fmt.Fprintf(w, "test for rule %s: %s (%s)\n", pos[1], res.Outcome, res.Reason)
					return
				}
				_, _ = fmt.Fprintf(w, "test for rule %s: %s\n", pos[1], res.Outcome)
			}, err
		},
	}
}
