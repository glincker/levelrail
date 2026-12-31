package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	onCallNobody       = "nobody"
	onCallCoverDefault = 8 * time.Hour
)

// onCallCoverPlan is what cover shows before writing, and what it wrote.
type onCallCoverPlan struct {
	Schedule string                     `json:"schedule"`
	Override apiclient.OnCallOverride   `json:"override"`
	Current  []apiclient.OnCallSpan     `json:"current"`
	Replaces []apiclient.OnCallOverride `json:"outranks,omitempty"`
	Applied  bool                       `json:"applied"`
	Still    []apiclient.OnCallSpan     `json:"still_unreachable,omitempty"`
}

func runOnCallCheck(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: e822b982052c
	var schedule string
	var days int
	unreachable := false
	code := runAPICmd(prog, apiCmd{label: "oncall check", usage: onCallUsage,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&schedule, "schedule", "", "schedule name or ID")
			fs.IntVar(&days, "days", 0, "days to look ahead")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			var reports []apiclient.OnCallReport
			if schedule == "" {
				list, err := c.OnCallCheck(ctx, days)
				if err != nil {
					return nil, nil, err
				}
				reports = list
			} else {
				s, err := findOnCallSchedule(ctx, c, schedule)
				if err != nil {
					return nil, nil, err
				}
				one, err := c.OnCallScheduleCheck(ctx, s.ID, days)
				if err != nil {
					return nil, nil, err
				}
				reports = []apiclient.OnCallReport{one}
			}
			for _, r := range reports {
				unreachable = unreachable || r.Verdict == onCallNobody
			}
			return reports, func(w io.Writer) { printOnCallReports(w, reports) }, nil
		}}, args, stdout, stderr, lookupEnv)
	if code == exitOK && unreachable {
		return exitCheckFailed
	}
	return code
}

func findOnCallSchedule(ctx context.Context, c *Client, want string) (apiclient.OnCallSchedule, error) {
	list, err := c.ListOnCallSchedules(ctx)
	if err != nil {
		return apiclient.OnCallSchedule{}, err
	}
	for _, s := range list {
		if s.ID == want || s.Name == want {
			return s, nil
		}
	}
	return apiclient.OnCallSchedule{}, newValidationError("no on-call schedule named %q", want)
}

// onCallCoverOverride resolves the person and channel, and refuses an override that would reach nobody.
func onCallCoverOverride(ctx context.Context, c *Client, s apiclient.OnCallSchedule, user string) (apiclient.OnCallOverride, error) {
	id, known := user, false
	// A caller without root sees only their own account, so members stay accepted below.
	if users, err := c.ListUsers(ctx); err == nil {
		for _, u := range users {
			if u.ID == user || strings.EqualFold(u.Email, user) || strings.EqualFold(u.DisplayName, user) {
				id, known = u.ID, true
				break
			}
		}
	}
	o := apiclient.OnCallOverride{UserID: id}
	for _, m := range s.Members {
		if m.UserID == id {
			o.ChannelID, known = m.ChannelID, true
		}
	}
	if !known {
		return o, newValidationError("%q is not in the user list and not in the rotation", user)
	}
	if o.ChannelID == "" && s.DefaultChannelID == "" {
		return o, newValidationError("no channel would reach %q: the person has none in this rotation and the schedule has no default channel", user)
	}
	return o, nil
}

// onCallWindow picks the first unreachable span unless the caller gave a time.
func onCallWindow(report apiclient.OnCallReport, from string, length time.Duration, now time.Time) (time.Time, time.Time, error) {
	if from == "" && length == 0 {
		for _, sp := range report.Spans {
			if sp.Verdict == onCallNobody {
				return sp.From, sp.Until, nil
			}
		}
	}
	start := now
	if from != "" {
		t, err := time.Parse(time.RFC3339, from)
		if err != nil {
			return start, start, newValidationError("--from must be RFC3339")
		}
		start = t
	}
	if length == 0 {
		length = onCallCoverDefault
	}
	if length < 0 {
		return start, start, newValidationError("--for must be positive")
	}
	return start, start.Add(length), nil
}

func runOnCallCover(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var user, from string
	var length time.Duration
	var dryRun, yes bool
	unconfirmed := false
	code := runAPICmd(prog, apiCmd{label: "oncall cover", usage: onCallUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&user, "user", "", "person taking over")
			fs.StringVar(&from, "from", "", "start, RFC3339 (default: the first unreachable time)")
			fs.DurationVar(&length, "for", 0, "length, such as 8h")
			fs.BoolVar(&dryRun, "dry-run", false, "show the plan only")
			fs.BoolVar(&yes, "yes", false, "add the override")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if user == "" {
				return nil, nil, newValidationError("--user is required")
			}
			s, err := findOnCallSchedule(ctx, c, pos[0])
			if err != nil {
				return nil, nil, err
			}
			o, err := onCallCoverOverride(ctx, c, s, user)
			if err != nil {
				return nil, nil, err
			}
			report, err := c.OnCallScheduleCheck(ctx, s.ID, 0)
			if err != nil {
				return nil, nil, err
			}
			if o.StartsAt, o.EndsAt, err = onCallWindow(report, from, length, time.Now().UTC().Truncate(time.Second)); err != nil {
				return nil, nil, err
			}
			plan := &onCallCoverPlan{Schedule: s.Name}
			for _, sp := range report.Spans {
				if sp.From.Before(o.EndsAt) && o.StartsAt.Before(sp.Until) {
					plan.Current = append(plan.Current, sp)
				}
			}
			for _, old := range s.Overrides {
				if old.StartsAt.Before(o.EndsAt) && o.StartsAt.Before(old.EndsAt) {
					plan.Replaces = append(plan.Replaces, old)
				}
				// The rotation keeps the older override on an equal start, so begin one second later.
				if old.StartsAt.Equal(o.StartsAt) {
					o.StartsAt = o.StartsAt.Add(time.Second)
				}
			}
			plan.Override = o
			table := func(w io.Writer) { printOnCallCover(w, plan) }
			if dryRun || !yes {
				unconfirmed = !dryRun
				return plan, table, nil
			}
			if plan.Override, err = c.AddOnCallOverride(ctx, s.ID, o); err != nil {
				return nil, nil, err
			}
			plan.Applied = true
			after, err := c.OnCallScheduleCheck(ctx, s.ID, 0)
			if err != nil {
				return nil, nil, fmt.Errorf("override added, but the new check failed: %w", err)
			}
			for _, sp := range after.Spans {
				if sp.Verdict == onCallNobody && sp.From.Before(o.EndsAt) && o.StartsAt.Before(sp.Until) {
					plan.Still = append(plan.Still, sp)
				}
			}
			return plan, table, nil
		}}, args, stdout, stderr, lookupEnv)
	if code == exitOK && unconfirmed {
		return exitUsage
	}
	return code
}

func onCallIssueText(i apiclient.OnCallIssue) string {
	channel := i.Channel
	if channel == "" {
		channel = i.ChannelID
	}
	var text string
	switch i.Code {
	case "empty_rotation":
		return "nobody is in the rotation"
	case "no_steps":
		return "the schedule has no escalation steps"
	case "no_next":
		text = "there is no next person in a rotation of one"
	case "person_removed", "person_unknown":
		text = i.UserID + " is not found in the user list"
	case "no_channel":
		text = "no channel is set"
	case "channel_missing":
		text = "channel " + channel + " was deleted"
	case "channel_disabled":
		text = "channel " + channel + " is disabled"
	case "channel_failing":
		text = "the last deliveries of channel " + channel + " failed"
	default:
		text = i.Code
	}
	return fmt.Sprintf("step %d: %s", i.Step, text)
}

func printOnCallSpans(out io.Writer, spans []apiclient.OnCallSpan) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "FROM\tUNTIL\tON CALL\tREACHES\tWHY")
	for _, sp := range spans {
		why := make([]string, 0, len(sp.Issues))
		for _, i := range sp.Issues {
			why = append(why, onCallIssueText(i))
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", sp.From.Format(time.RFC3339), sp.Until.Format(time.RFC3339), sp.UserID, sp.Verdict, strings.Join(why, "; "))
	}
	_ = tw.Flush()
}

func printOnCallReports(out io.Writer, reports []apiclient.OnCallReport) {
	if len(reports) == 0 {
		_, _ = fmt.Fprintln(out, "no enabled on-call schedules")
		return
	}
	for _, r := range reports {
		_, _ = fmt.Fprintf(out, "%s: %s (until %s)\n", r.Schedule, r.Verdict, r.Until.Format(time.RFC3339))
		if len(r.Spans) > 0 {
			printOnCallSpans(out, r.Spans)
		}
	}
}

func printOnCallCover(out io.Writer, p *onCallCoverPlan) {
	_, _ = fmt.Fprintf(out, "%s: %s takes over from %s until %s\n", p.Schedule, p.Override.UserID,
		p.Override.StartsAt.Format(time.RFC3339), p.Override.EndsAt.Format(time.RFC3339))
	if len(p.Current) > 0 {
		_, _ = fmt.Fprintln(out, "current problems in this time:")
		printOnCallSpans(out, p.Current)
	}
	for _, o := range p.Replaces {
		_, _ = fmt.Fprintf(out, "overlaps the override for %s, %s to %s\n", o.UserID, o.StartsAt.Format(time.RFC3339), o.EndsAt.Format(time.RFC3339))
	}
	if !p.Applied {
		_, _ = fmt.Fprintln(out, "nothing changed, pass --yes to add the override")
		return
	}
	_, _ = fmt.Fprintln(out, "override", p.Override.ID, "added")
	if len(p.Still) > 0 {
		_, _ = fmt.Fprintln(out, "still reaches nobody:")
		printOnCallSpans(out, p.Still)
	}
}
