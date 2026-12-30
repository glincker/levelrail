package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	timeMachineDefaultLimit = 20
	// Bounds of the client side --resource search.
	timeMachinePageSize = 100
	timeMachineMaxPages = 10
	timeMachineShown    = 3
)

// runTimeMachine dispatches "time-machine <verb>".
func runTimeMachine(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 54911a4ae71d
	if len(args) > 0 && args[0] == "restore" {
		return runTimeMachineRestore(prog, args[1:], stdout, stderr, lookupEnv)
	}
	subs := map[string]apiCmd{"list": timeMachineListCommand(), "show": timeMachineShowCommand(), "diff": timeMachineDiffCommand(),
		"save": timeMachineSaveCommand(), "label": timeMachineLabelCommand(),
		"pin": timeMachinePinCommand("pin", true), "unpin": timeMachinePinCommand("unpin", false)}
	return dispatchSub(prog, "time-machine", timeMachineUsage, subs, args, stdout, stderr, lookupEnv)
}

func timeMachineUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s time-machine list [--limit N] [--resource NAME]     points, newest first: who changed what
  %[1]s time-machine show <id>                              one point and the documents it holds
  %[1]s time-machine diff <id> [--to <id>]                  what differs from now, or from another point
  %[1]s time-machine save [--label TEXT]                    record a pinned point now
  %[1]s time-machine restore <id> [--only App/web]... [--plan] [--yes]
  %[1]s time-machine label <id> --label TEXT
  %[1]s time-machine pin <id>
  %[1]s time-machine unpin <id>

Wherever <id> goes, --at works instead: a local time such as --at "2026-12-29 14:00",
or how long ago, such as --at 2h or --at 3d.

restore shows the plan and asks before it writes. It never deletes what was
created since, and it never changes env values or data. --plan only shows.
`, prog)
}

// pointRef is the <id> argument or its --at replacement.
type pointRef struct {
	at     string
	picked string
}

func (p *pointRef) bind(fs *flag.FlagSet) {
	fs.StringVar(&p.at, "at", "", `use the point in force then: a local time "2006-01-02 15:04", or how long ago such as 2h or 3d`)
}

// parsePointTime reads --at as a local time or as an age.
func parsePointTime(s string, now time.Time) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, now.Location()); err == nil {
			return t, nil
		}
	}
	if days, ok := strings.CutSuffix(s, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil && n > 0 {
			return now.AddDate(0, 0, -n), nil
		}
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return now.Add(-d), nil
	}
	return time.Time{}, newValidationError(`--at %q is not a time: use "2006-01-02 15:04" or an age such as 2h or 3d`, s)
}

func localTime(t time.Time) string { return t.Local().Format("2006-01-02 15:04 MST") }

func (p *pointRef) resolve(ctx context.Context, c *Client, pos []string) (int64, error) {
	switch {
	case p.at != "" && len(pos) > 0:
		return 0, newValidationError("pass an id or --at, not both")
	case p.at != "":
		when, err := parsePointTime(p.at, time.Now())
		if err != nil {
			return 0, err
		}
		point, err := c.TimeMachineAt(ctx, when)
		if err != nil {
			return 0, timeMachineError(cliProg, err)
		}
		p.picked = fmt.Sprintf("picked point %d, recorded %s (local time)", point.ID, localTime(point.At))
		return point.ID, nil
	case len(pos) == 0:
		return 0, newValidationError("which point? pass its id or --at; see %s time-machine list", cliProg)
	}
	return parsePointID(pos[0])
}

func parsePointID(s string) (int64, error) {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return 0, newValidationError("%q is not a point id; see %s time-machine list", s, cliProg)
	}
	return id, nil
}

func (p *pointRef) note(w io.Writer) {
	if p.picked != "" {
		_, _ = fmt.Fprintln(w, p.picked)
	}
}

func timeMachineError(prog string, err error) error {
	return fmt.Errorf("%w (next: %s time-machine list)", err, prog)
}

func pointWho(p apiclient.TimeMachinePoint) string {
	var actors []string
	for _, c := range p.Causes {
		if c.Actor != "" && !slices.Contains(actors, c.Actor) {
			actors = append(actors, c.Actor)
		}
	}
	return orDash(strings.Join(actors, ", "))
}

// pointSummary reads like "web changed, redis added".
func pointSummary(p apiclient.TimeMachinePoint) string {
	total := p.Changes.Added + p.Changes.Changed + p.Changes.Removed
	var parts []string
	for _, it := range p.Changes.Items[:min(len(p.Changes.Items), timeMachineShown)] {
		parts = append(parts, sanitizeServerText(it.Name+" "+it.Op))
	}
	if more := total - len(parts); more > 0 {
		parts = append(parts, fmt.Sprintf("%d more", more))
	}
	return orDash(strings.Join(parts, ", "))
}

func pointTouches(p apiclient.TimeMachinePoint, resource string) bool {
	return slices.ContainsFunc(p.Changes.Items, func(it apiclient.TimeMachineChange) bool {
		return it.Name == resource || it.Kind+"/"+it.Name == resource
	})
}

func listTimeMachine(ctx context.Context, c *Client, limit int, resource string) (apiclient.TimeMachineList, error) {
	if resource == "" {
		return c.TimeMachine(ctx, limit, 0)
	}
	var out apiclient.TimeMachineList
	before := int64(0)
	for page := 0; page < timeMachineMaxPages; page++ {
		got, err := c.TimeMachine(ctx, timeMachinePageSize, before)
		if err != nil {
			return out, err
		}
		out.Enabled, out.KeepDays, out.NextBefore = got.Enabled, got.KeepDays, got.NextBefore
		for _, p := range got.Items {
			if pointTouches(p, resource) && len(out.Items) < limit {
				out.Items = append(out.Items, p)
			}
		}
		if before = got.NextBefore; before == 0 || len(out.Items) >= limit {
			break
		}
	}
	return out, nil
}

func printTimeMachineList(w io.Writer, list apiclient.TimeMachineList, resource string) {
	if !list.Enabled {
		_, _ = fmt.Fprintf(w, "recording is off; turn it on: %s settings runtime set time_machine.enabled true\n", cliProg)
	}
	if len(list.Items) == 0 {
		if resource != "" {
			_, _ = fmt.Fprintf(w, "no recorded point changed %s; see them all: %s time-machine list\n", resource, cliProg)
			return
		}
		_, _ = fmt.Fprintf(w, "no points yet; record one: %s time-machine save\n", cliProg)
		return
	}
	tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tWHEN\tWHO\tCHANGES\tLABEL\tPIN")
	for _, p := range list.Items {
		pin := ""
		if p.Pinned {
			pin = "*"
		}
		_, _ = fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\n", p.ID, ago(p.At), sanitizeServerText(pointWho(p)), pointSummary(p), sanitizeServerText(p.Label), pin)
	}
	_ = tw.Flush()
}

func timeMachineListCommand() apiCmd {
	var limit int
	var resource string
	return apiCmd{label: "time-machine list", usage: timeMachineUsage,
		setup: func(fs *flag.FlagSet) {
			fs.IntVar(&limit, "limit", timeMachineDefaultLimit, "most points to list")
			fs.StringVar(&resource, "resource", "", "only points that changed this resource, as NAME or Kind/NAME")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			list, err := listTimeMachine(ctx, c, limit, resource)
			if err != nil {
				err = fmt.Errorf("%w (next: %s doctor)", err, cliProg)
			}
			return list, func(w io.Writer) { printTimeMachineList(w, list, resource) }, err
		}}
}

func printPointWarnings(w io.Writer, warnings []string) {
	for _, warn := range warnings {
		_, _ = fmt.Fprintf(w, "warning: %s\n", sanitizeServerText(warn))
	}
}

func timeMachineShowCommand() apiCmd {
	var ref pointRef
	return apiCmd{label: "time-machine show", usage: timeMachineUsage, optional: 1, setup: ref.bind, after: ref.note,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			id, err := ref.resolve(ctx, c, pos)
			if err != nil {
				return nil, nil, err
			}
			p, err := c.TimeMachineShow(ctx, id)
			if err != nil {
				err = timeMachineError(cliProg, err)
			}
			return p, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "point %d  %s (%s)  by %s\n%s\n", p.ID, localTime(p.At), ago(p.At), sanitizeServerText(pointWho(p.TimeMachinePoint)), pointSummary(p.TimeMachinePoint))
				if p.Label != "" {
					_, _ = fmt.Fprintf(w, "label: %s\n", sanitizeServerText(p.Label))
				}
				for _, f := range p.Files {
					_, _ = fmt.Fprintf(w, "  %s %s\n", f.Kind, sanitizeServerText(f.Name))
				}
				printPointWarnings(w, p.Warnings)
			}, err
		}}
}

func timeMachineDiffCommand() apiCmd {
	var ref pointRef
	var to string
	return apiCmd{label: "time-machine diff", usage: timeMachineUsage, optional: 1, after: ref.note,
		setup: func(fs *flag.FlagSet) {
			ref.bind(fs)
			fs.StringVar(&to, "to", "", "compare with this point id instead of now")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if to != "" && to != "now" {
				if _, err := parsePointID(to); err != nil {
					return nil, nil, err
				}
			}
			id, err := ref.resolve(ctx, c, pos)
			if err != nil {
				return nil, nil, err
			}
			d, err := c.TimeMachineCompare(ctx, id, to)
			if err != nil {
				err = timeMachineError(cliProg, err)
			}
			return d, func(w io.Writer) {
				if len(d.Items) == 0 {
					_, _ = fmt.Fprintln(w, "no differences")
				}
				for _, it := range d.Items {
					_, _ = fmt.Fprintf(w, "%s %s/%s\n", it.Op, it.Kind, sanitizeServerText(it.Name))
					for _, f := range it.Fields {
						_, _ = fmt.Fprintf(w, "    %s\n", sanitizeServerText(fieldLine(f)))
					}
				}
				printPointWarnings(w, d.Warnings)
			}, err
		}}
}

func timeMachineSaveCommand() apiCmd {
	var label string
	return apiCmd{label: "time-machine save", usage: timeMachineUsage,
		setup: func(fs *flag.FlagSet) { fs.StringVar(&label, "label", "", "a name to find this point by") },
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			p, err := c.SaveTimeMachinePoint(ctx, label)
			if err != nil {
				err = fmt.Errorf("%w (next: %s doctor)", err, cliProg)
			}
			return p, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "saved point %d (pinned); come back to it: %s time-machine restore %d\n", p.ID, cliProg, p.ID)
				printPointWarnings(w, p.Warnings)
			}, err
		}}
}

// timeMachineEdit is label, pin and unpin: resolve the point, then patch it.
func timeMachineEdit(verb string, setup func(*flag.FlagSet), values func() (*string, *bool, error), done func(int64) string) apiCmd {
	var ref pointRef
	return apiCmd{label: "time-machine " + verb, usage: timeMachineUsage, optional: 1, after: ref.note,
		setup: func(fs *flag.FlagSet) {
			ref.bind(fs)
			if setup != nil {
				setup(fs)
			}
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			label, pinned, err := values()
			if err != nil {
				return nil, nil, err
			}
			id, err := ref.resolve(ctx, c, pos)
			if err != nil {
				return nil, nil, err
			}
			p, err := c.UpdateTimeMachinePoint(ctx, id, label, pinned)
			if err != nil {
				err = timeMachineError(cliProg, err)
			}
			return p, func(w io.Writer) { _, _ = fmt.Fprintln(w, done(id)) }, err
		}}
}

func timeMachineLabelCommand() apiCmd {
	var label string
	return timeMachineEdit("label",
		func(fs *flag.FlagSet) { fs.StringVar(&label, "label", "", "the new label (required)") },
		func() (*string, *bool, error) {
			if label == "" {
				return nil, nil, newValidationError("--label is required: %s time-machine label <id> --label TEXT", cliProg)
			}
			return &label, nil, nil
		},
		func(id int64) string { return fmt.Sprintf("point %d labelled %q", id, label) })
}

func timeMachinePinCommand(verb string, pinned bool) apiCmd {
	return timeMachineEdit(verb, nil,
		func() (*string, *bool, error) { return nil, &pinned, nil },
		func(id int64) string {
			if pinned {
				return fmt.Sprintf("point %d pinned, it is kept until you unpin it", id)
			}
			return fmt.Sprintf("point %d unpinned", id)
		})
}
