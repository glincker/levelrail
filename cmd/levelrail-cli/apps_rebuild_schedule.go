package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const weeklyRebuildCron = "0 4 * * 0"

func appsRebuildScheduleUsage(prog string) string {
	// ref: 426b3db4412b
	return fmt.Sprintf(`Usage:
  %[1]s apps rebuild-schedule <app> [--weekly | --cron EXPR | --off] [--timezone TZ] [flags]

Rebuilds the app's latest commit without cache and with fresh base images on a
schedule. --weekly is Sunday 04:00. With no option it shows the schedule.
Deploy freezes and approvals apply.
`, prog)
}

func runAppsRebuildSchedule(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var cron, timezone string
	var weekly, off bool
	var words scheduleNote
	return runAPICmd(prog, apiCmd{label: "apps rebuild-schedule", usage: appsRebuildScheduleUsage, args: 1,
		after: func(w io.Writer) { words.print(w, timezone) },
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&cron, "cron", "", "cron expression"+scheduleWordsHelp)
			fs.StringVar(&timezone, "timezone", "", "IANA timezone, default UTC")
			fs.BoolVar(&weekly, "weekly", false, "every Sunday at 04:00")
			fs.BoolVar(&off, "off", false, "remove the schedule")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if weekly && cron == "" {
				cron = weeklyRebuildCron
			}
			if off && cron != "" {
				return nil, nil, newValidationError("use --off or a schedule, not both")
			}
			var werr error
			if words, werr = scheduleFromWords("cron", &cron); werr != nil {
				return nil, nil, werr
			}
			var got apiclient.RebuildSchedule
			var err error
			switch {
			case off:
				got, err = c.DeleteRebuildSchedule(ctx, pos[0])
			case cron != "":
				got, err = c.SetRebuildSchedule(ctx, pos[0], cron, timezone)
			default:
				got, err = c.GetRebuildSchedule(ctx, pos[0])
			}
			if err != nil {
				return nil, nil, err
			}
			return got, func(w io.Writer) {
				if !got.Enabled {
					_, _ = fmt.Fprintln(w, "no rebuild schedule")
					return
				}
				_, _ = fmt.Fprintf(w, "rebuilds %q (%s), next %s\n", got.Cron, got.Timezone, got.NextFireAt.Format(time.RFC3339))
				if got.LastResult != "" {
					_, _ = fmt.Fprintf(w, "last %s: %s\n", got.LastFired.Format(time.RFC3339), got.LastResult)
				}
			}, nil
		}}, args, stdout, stderr, lookupEnv)
}
