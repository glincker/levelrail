package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runFreeze(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 4faa439bbb20
	return dispatchSub(prog, "freeze", freezeUsage, freezeCommands(), args, stdout, stderr, lookupEnv)
}

func freezeUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s freeze list
  %[1]s freeze create --name NAME (--start RFC3339 --end RFC3339 | --weekdays fri,sat --time 22:00 --duration 10h)
        [--timezone ZONE] [--env NAME | --apps web,api] [--reason TEXT]
  %[1]s freeze delete <freeze-id>
  %[1]s freeze active [--app NAME] [--env NAME]

A freeze refuses every deploy to the apps it covers (409 naming the freeze) until it ends.
A root caller can still deploy with "apps deploy --override-freeze --override-reason TEXT".
`, prog)
}

func parseWeekdays(s string) ([]int, error) {
	names := map[string]int{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}
	var out []int
	for _, part := range strings.Split(s, ",") {
		part = strings.ToLower(strings.TrimSpace(part))
		if part == "" {
			continue
		}
		if n, ok := names[part[:min(3, len(part))]]; ok {
			out = append(out, n)
		} else if n, err := strconv.Atoi(part); err == nil && n >= 0 && n <= 6 {
			out = append(out, n)
		} else {
			return nil, fmt.Errorf("weekday %q: use sun..sat or 0..6", part)
		}
	}
	return out, nil
}

func freezeCommands() map[string]apiCmd {
	var f apiclient.DeployFreeze
	var start, end, weekdays, apps, duration, app, env string
	return map[string]apiCmd{
		"list": {label: "freeze list", usage: freezeUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				list, err := c.ListDeployFreezes(ctx)
				return list, func(w io.Writer) { printFreezes(w, list) }, err
			}},
		"create": {label: "freeze create", usage: freezeUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&f.Name, "name", "", "freeze name")
				fs.StringVar(&start, "start", "", "one-off start, RFC3339")
				fs.StringVar(&end, "end", "", "one-off end, RFC3339")
				fs.StringVar(&weekdays, "weekdays", "", "weekly freeze days, e.g. fri,sat")
				fs.StringVar(&f.StartTime, "time", "", "weekly start time HH:MM")
				fs.StringVar(&duration, "duration", "", "weekly length, e.g. 10h or 90m")
				fs.StringVar(&f.Timezone, "timezone", "UTC", "IANA timezone of a weekly window")
				fs.StringVar(&f.Environment, "env", "", "freeze one environment")
				fs.StringVar(&apps, "apps", "", "freeze these apps, comma separated")
				fs.StringVar(&f.Reason, "reason", "", "why, shown in the refusal")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				if err := fillFreeze(&f, start, end, weekdays, apps, duration); err != nil {
					return nil, nil, err
				}
				out, err := c.CreateDeployFreeze(ctx, f)
				return out, func(w io.Writer) { printFreezes(w, []apiclient.DeployFreeze{out}) }, err
			}},
		"delete": {label: "freeze delete", usage: freezeUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				err := c.DeleteDeployFreeze(ctx, pos[0])
				return map[string]string{"deleted": pos[0]}, func(w io.Writer) { _, _ = fmt.Fprintln(w, "deleted", pos[0]) }, err
			}},
		"active": {label: "freeze active", usage: freezeUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&app, "app", "", "app name")
				fs.StringVar(&env, "env", "", "environment name")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				out, err := c.ActiveDeployFreeze(ctx, app, env)
				return out, func(w io.Writer) {
					if !out.Frozen || out.Freeze == nil {
						_, _ = fmt.Fprintln(w, "no freeze is active")
						return
					}
					_, _ = fmt.Fprintf(w, "frozen by %q until %s\n", out.Freeze.Name, out.Until.Format(time.RFC3339))
				}, err
			}},
	}
}

func fillFreeze(f *apiclient.DeployFreeze, start, end, weekdays, apps, duration string) error {
	switch {
	case start != "" || end != "":
		from, err1 := time.Parse(time.RFC3339, start)
		to, err2 := time.Parse(time.RFC3339, end)
		if err1 != nil || err2 != nil {
			return errors.New("--start and --end must both be RFC3339 times")
		}
		f.Kind, f.StartsAt, f.EndsAt = "once", from, to
	case weekdays != "":
		days, err := parseWeekdays(weekdays)
		if err != nil {
			return err
		}
		d, err := time.ParseDuration(duration)
		if err != nil || f.StartTime == "" {
			return errors.New("a weekly freeze needs --time HH:MM and --duration like 10h")
		}
		f.Kind, f.Weekdays, f.DurationMinutes = "weekly", days, int(d/time.Minute)
	default:
		return errors.New("give --start and --end, or --weekdays with --time and --duration")
	}
	switch {
	case apps != "":
		f.Scope, f.Apps = "apps", strings.Split(apps, ",")
	case f.Environment != "":
		f.Scope = "environment"
	default:
		f.Scope = "all"
	}
	return nil
}

func printFreezes(out io.Writer, list []apiclient.DeployFreeze) {
	if len(list) == 0 {
		_, _ = fmt.Fprintln(out, "no named freezes")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tKIND\tSCOPE\tREASON")
	for _, f := range list {
		scope := f.Scope
		switch f.Scope {
		case "environment":
			scope += " " + f.Environment
		case "apps":
			scope += " " + strings.Join(f.Apps, ",")
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", f.ID, f.Name, f.Kind, scope, f.Reason)
	}
	_ = tw.Flush()
}
