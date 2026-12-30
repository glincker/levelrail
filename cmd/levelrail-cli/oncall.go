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

func runOnCall(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: eecc1e02f455
	if len(args) > 0 {
		switch args[0] {
		case "check":
			return runOnCallCheck(prog, args[1:], stdout, stderr, lookupEnv)
		case "cover":
			return runOnCallCover(prog, args[1:], stdout, stderr, lookupEnv)
		case "now":
			return runAPICmd(prog, onCallNowCommand(), args[1:], stdout, stderr, lookupEnv)
		case "schedules":
			return dispatchSub(prog, "oncall schedules", onCallUsage, onCallScheduleCommands(), args[1:], stdout, stderr, lookupEnv)
		case "override":
			return dispatchSub(prog, "oncall override", onCallUsage, onCallOverrideCommands(), args[1:], stdout, stderr, lookupEnv)
		}
	}
	return dispatchSub(prog, "oncall", onCallUsage, map[string]apiCmd{}, args, stdout, stderr, lookupEnv)
}

func onCallUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s oncall now [--schedule NAME]
  %[1]s oncall check [--schedule NAME] [--days N]
  %[1]s oncall cover <schedule> --user NAME [--from RFC3339] [--for 8h] [--dry-run] [--yes]
  %[1]s oncall schedules list
  %[1]s oncall schedules create --name NAME --members ann,bob[:CHANNEL] [--handoff weekly|daily] [--weekday 1] [--time 09:00]
        [--timezone ZONE] [--start-date YYYY-MM-DD] [--app NAME] [--channel ID|NAME] [--steps 0:oncall,10:next,30:channel=ID]
  %[1]s oncall schedules delete <schedule-id>
  %[1]s oncall override add <schedule-id> --user NAME --start RFC3339 --end RFC3339 [--channel ID|NAME]
  %[1]s oncall override remove <schedule-id> <override-id>

A schedule rotates through its members at the handoff time. Steps escalate an alert
nobody has acknowledged in the Inbox: after N minutes notify the current person
(oncall), the next person (next) or a named channel (channel=ID).

check exits 1 when at some time a page would reach nobody. cover adds an override,
by default over the first such time.
`, prog)
}

func onCallNowCommand() apiCmd {
	var schedule string
	return apiCmd{label: "oncall now", usage: onCallUsage,
		setup: func(fs *flag.FlagSet) { fs.StringVar(&schedule, "schedule", "", "schedule name or ID") },
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			list, err := c.OnCallNow(ctx, schedule)
			return list, func(w io.Writer) { printOnCallNow(w, list) }, err
		}}
}

func parseOnCallMembers(s string) ([]apiclient.OnCallMember, error) {
	var out []apiclient.OnCallMember
	for _, part := range strings.Split(s, ",") {
		user, ch, _ := strings.Cut(strings.TrimSpace(part), ":")
		if user == "" {
			return nil, errors.New("--members needs a comma separated list like ann,bob:CHANNEL")
		}
		out = append(out, apiclient.OnCallMember{UserID: user, ChannelID: ch})
	}
	return out, nil
}

func parseOnCallSteps(s string) ([]apiclient.OnCallStep, error) {
	var out []apiclient.OnCallStep
	if s == "" {
		return out, nil
	}
	for _, part := range strings.Split(s, ",") {
		mins, target, ok := strings.Cut(strings.TrimSpace(part), ":")
		n, err := strconv.Atoi(mins)
		if !ok || err != nil {
			return nil, fmt.Errorf("step %q must look like 10:next", part)
		}
		st := apiclient.OnCallStep{AfterMinutes: n, Target: target}
		if name, id, has := strings.Cut(target, "="); has {
			st.Target, st.ChannelID = name, id
		}
		out = append(out, st)
	}
	return out, nil
}

func onCallScheduleCommands() map[string]apiCmd {
	s := apiclient.OnCallSchedule{Enabled: true}
	var members, steps string
	return map[string]apiCmd{
		"list": {label: "oncall schedules list", usage: onCallUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				list, err := c.ListOnCallSchedules(ctx)
				return list, func(w io.Writer) { printOnCallSchedules(w, list) }, err
			}},
		"create": {label: "oncall schedules create", usage: onCallUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&s.Name, "name", "", "schedule name")
				fs.StringVar(&members, "members", "", "rotation order: user[:channel],user[:channel]")
				fs.StringVar(&s.Handoff, "handoff", "weekly", "weekly or daily")
				fs.IntVar(&s.HandoffWeekday, "weekday", 1, "handoff weekday for weekly rotations, 0 is Sunday")
				fs.StringVar(&s.HandoffTime, "time", "09:00", "handoff time HH:MM")
				fs.StringVar(&s.Timezone, "timezone", "UTC", "IANA timezone of the handoff time")
				fs.StringVar(&s.StartDate, "start-date", "", "date the first member starts, YYYY-MM-DD (default today)")
				fs.StringVar(&s.App, "app", "", "only escalate alerts about this app")
				fs.StringVar(&s.DefaultChannelID, "channel", "", "channel (id or name) used when a person has none")
				fs.StringVar(&steps, "steps", "0:oncall,15:next", "escalation: minutes:oncall|next|channel=ID, comma separated")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				var err error
				if s.Members, err = parseOnCallMembers(members); err != nil {
					return nil, nil, err
				}
				if s.Steps, err = parseOnCallSteps(steps); err != nil {
					return nil, nil, err
				}
				out, err := c.CreateOnCallSchedule(ctx, s)
				return out, func(w io.Writer) { printOnCallSchedules(w, []apiclient.OnCallSchedule{out}) }, err
			}},
		"delete": {label: "oncall schedules delete", usage: onCallUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				err := c.DeleteOnCallSchedule(ctx, pos[0])
				return map[string]string{"deleted": pos[0]}, func(w io.Writer) { _, _ = fmt.Fprintln(w, "deleted", pos[0]) }, err
			}},
	}
}

func onCallOverrideCommands() map[string]apiCmd {
	var user, channel, start, end string
	return map[string]apiCmd{
		"add": {label: "oncall override add", usage: onCallUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&user, "user", "", "person taking over")
				fs.StringVar(&channel, "channel", "", "channel (id or name) that reaches them")
				fs.StringVar(&start, "start", "", "start, RFC3339")
				fs.StringVar(&end, "end", "", "end, RFC3339")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				from, err1 := time.Parse(time.RFC3339, start)
				to, err2 := time.Parse(time.RFC3339, end)
				if user == "" || err1 != nil || err2 != nil {
					return nil, nil, errors.New("--user, --start and --end (RFC3339) are required")
				}
				out, err := c.AddOnCallOverride(ctx, pos[0], apiclient.OnCallOverride{UserID: user, ChannelID: channel, StartsAt: from, EndsAt: to})
				return out, func(w io.Writer) { _, _ = fmt.Fprintln(w, "override", out.ID, "added") }, err
			}},
		"remove": {label: "oncall override remove", usage: onCallUsage, args: 2,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				err := c.DeleteOnCallOverride(ctx, pos[0], pos[1])
				return map[string]string{"removed": pos[1]}, func(w io.Writer) { _, _ = fmt.Fprintln(w, "removed", pos[1]) }, err
			}},
	}
}

func printOnCallNow(out io.Writer, list []apiclient.OnCallNow) {
	if len(list) == 0 {
		_, _ = fmt.Fprintln(out, "nobody is on call: no enabled schedule has members")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SCHEDULE\tON CALL\tOVERRIDE\tNEXT")
	for _, n := range list {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%t\t%s\n", n.Schedule, n.UserID, n.Override, n.Next.UserID)
	}
	_ = tw.Flush()
}

func printOnCallSchedules(out io.Writer, list []apiclient.OnCallSchedule) {
	if len(list) == 0 {
		_, _ = fmt.Fprintln(out, "no on-call schedules")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tHANDOFF\tTIMEZONE\tMEMBERS\tSTEPS\tENABLED")
	for _, s := range list {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s %s\t%s\t%d\t%d\t%t\n", s.ID, s.Name, s.Handoff, s.HandoffTime, s.Timezone, len(s.Members), len(s.Steps), s.Enabled)
	}
	_ = tw.Flush()
}
