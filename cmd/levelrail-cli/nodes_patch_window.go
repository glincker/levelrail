package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func nodesPatchWindowUsage(prog string) string {
	// ref: fde6d5465751
	return fmt.Sprintf(`Usage:
  %[1]s nodes patch-window <node> [--days 0,3 --hour 3 --hours 2 --timezone TZ --reboot | --off] [flags]

Installs security updates in a weekly window (0 is Sunday). With no option it
shows the window and the last run. Freeze windows are honored.
`, prog)
}

func runNodesPatchWindow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var days, timezone string
	var hour, hours int
	var reboot, off bool
	return runAPICmd(prog, apiCmd{label: "nodes patch-window", usage: nodesPatchWindowUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&days, "days", "", "weekdays, 0 is Sunday")
			fs.IntVar(&hour, "hour", 3, "start hour")
			fs.IntVar(&hours, "hours", 2, "window length in hours")
			fs.StringVar(&timezone, "timezone", "", "IANA timezone, default UTC")
			fs.BoolVar(&reboot, "reboot", false, "reboot when an update needs it and nothing runs on the server")
			fs.BoolVar(&off, "off", false, "remove the window")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if off && days != "" {
				return nil, nil, newValidationError("use --off or --days, not both")
			}
			var got apiclient.PatchWindow
			var err error
			switch {
			case off:
				got, err = c.SetPatchWindow(ctx, pos[0], apiclient.PatchWindow{})
			case days != "":
				list, perr := parseWeekdays(days)
				if perr != nil {
					return nil, nil, newValidationError("%s", perr.Error())
				}
				got, err = c.SetPatchWindow(ctx, pos[0], apiclient.PatchWindow{Enabled: true, Weekdays: list, StartHour: hour, Hours: hours, Timezone: timezone, Reboot: reboot})
			default:
				got, err = c.GetPatchWindow(ctx, pos[0])
			}
			if err != nil {
				return nil, nil, err
			}
			return got, func(w io.Writer) {
				if !got.Enabled {
					_, _ = fmt.Fprintln(w, "no update window")
					return
				}
				_, _ = fmt.Fprintf(w, "days %v at %02d:00 for %dh (%s), reboot %v\n", got.Weekdays, got.StartHour, got.Hours, got.Timezone, got.Reboot)
				if got.LastStatus != "" {
					_, _ = fmt.Fprintf(w, "last: %s %s\n", got.LastStatus, got.LastDetail)
				}
			}, nil
		}}, args, stdout, stderr, lookupEnv)
}
