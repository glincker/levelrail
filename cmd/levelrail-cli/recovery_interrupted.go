package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const interruptedStateRunning, interruptedStateDone = "running", "done"

// interruptedAction maps the verb in args[0] to the action the server knows.
func interruptedAction(args []string) (string, bool) {
	switch args[0] {
	case "start", "finish", "again":
		return args[0], true
	case "put-back":
		return "put_back", true
	}
	return "", false
}

func recoverInterruptedUsage(prog string) string {
	// ref: a2628d6d24b1
	return fmt.Sprintf(`Usage:
  %[1]s recover interrupted list [app]
        app moves and volume restores that a control plane restart cut off, whose app is still stopped
  %[1]s recover interrupted start <app> [--id ID] [--leave-stopped] [--yes]
        start the app with the files it has now
  %[1]s recover interrupted finish <app> [--id ID] [--yes]
        run the move again: every volume is copied from the start
  %[1]s recover interrupted put-back <app> [--id ID] [--leave-stopped] [--yes]
        put the files from before the restore back, then start the app
  %[1]s recover interrupted again <app> [--id ID] [--leave-stopped] [--yes]
        run the restore again, then start the app

Without --yes only the plan is shown. --leave-stopped does the work without starting the app.
--id is needed when more than one thing of the app was cut off. No volume is deleted.
%[2]s`, prog, commonFlagsHelp)
}

func runRecoverInterrupted(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	verb, rest := "list", args
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		verb, rest = rest[0], rest[1:]
	}
	if verb == "help" {
		_, _ = fmt.Fprint(stdout, recoverInterruptedUsage(prog))
		return exitOK
	}
	app := ""
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		app, rest = rest[0], rest[1:]
	}
	var id string
	var leave, yes bool
	c, code, ok := parseCLICall(prog, "recover interrupted "+verb, recoverInterruptedUsage(prog), rest, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&id, "id", "", "the cut off move or restore, needed when the app has more than one")
		fs.BoolVar(&leave, "leave-stopped", false, "do not start the app afterwards")
		fs.BoolVar(&yes, "yes", false, "do it, without this only the plan is shown")
	})
	if !ok {
		return code
	}
	if app == "" {
		app = c.fs.Arg(0)
	}
	ctx := context.Background()
	if verb == "list" {
		return listInterrupted(ctx, c, prog, app)
	}
	action, known := interruptedAction([]string{verb})
	if !known {
		return c.invalid("unknown command %q: use list, start, finish, put-back or again", verb)
	}
	if app == "" {
		return c.invalid("say which app: %s recover interrupted %s <app>", prog, verb)
	}
	if action == "finish" && leave {
		return c.invalid("a finished move starts the app, --leave-stopped is not possible")
	}
	work, err := c.client.GetInterruptedWork(ctx, app)
	if err != nil {
		return c.fail(fmt.Errorf("cut off work of %q: %w", app, err))
	}
	item, way, why := pickInterrupted(work, id, action)
	if why != "" {
		return c.invalid("%s", why)
	}
	if !yes {
		return c.render(interruptedOutput{Item: item}, func() {
			printInterruptedPlan(stdout, item, way, leave)
			_, _ = fmt.Fprintln(stdout, "\nplan only, nothing changed. Run it again with --yes to do it.")
		})
	}
	if !c.jsonOut {
		printInterruptedPlan(stderr, item, way, leave)
	}
	run, err := c.client.ResolveInterruptedWork(ctx, app, apiclient.ResolveInterruptedRequest{ID: item.ID, Action: action, PlanHash: item.PlanHash, LeaveStopped: leave})
	if err != nil {
		return c.fail(fmt.Errorf("%s for %q: %w", verb, app, err))
	}
	if run, err = waitInterruptedRun(ctx, c, prog, app, run); err != nil {
		return c.fail(err)
	}
	done := run.State == interruptedStateDone
	code = c.render(interruptedOutput{Applied: done, Item: item, Run: &run}, func() {
		_, _ = fmt.Fprintf(stdout, "%s: %s\n", app, sanitizeServerText(run.Message))
	})
	if code == exitOK && !done {
		return exitAPIError
	}
	return code
}

// interruptedOutput is the one JSON document of a decision.
type interruptedOutput struct {
	Applied bool                      `json:"applied"`
	Item    apiclient.InterruptedItem `json:"item"`
	Run     *apiclient.InterruptedRun `json:"run,omitempty"`
}

// pickInterrupted finds the one item the caller means. It never chooses between two.
func pickInterrupted(work apiclient.InterruptedWork, id, action string) (item apiclient.InterruptedItem, way apiclient.InterruptedAction, why string) {
	if work.Busy {
		return item, way, "a move or restore of this app is running, wait until it ends"
	}
	var fit []apiclient.InterruptedItem
	for _, it := range work.Items {
		if id == "" || it.ID == id {
			fit = append(fit, it)
		}
	}
	switch {
	case len(fit) == 0:
		return item, way, "nothing of this app waits for a decision"
	case len(fit) > 1:
		ids := make([]string, 0, len(fit))
		for _, it := range fit {
			ids = append(ids, sanitizeServerText(it.ID))
		}
		return item, way, "more than one thing was cut off, say which with --id: " + strings.Join(ids, ", ")
	}
	item = fit[0]
	i := slices.IndexFunc(item.Actions, func(a apiclient.InterruptedAction) bool { return a.Action == action })
	if i < 0 {
		return item, way, "this is not possible here. " + sanitizeServerText(item.Summary)
	}
	return item, item.Actions[i], ""
}

func printInterruptedPlan(out io.Writer, item apiclient.InterruptedItem, way apiclient.InterruptedAction, leave bool) {
	_, _ = fmt.Fprintln(out, sanitizeServerText(item.Summary))
	_, _ = fmt.Fprintf(out, "  do    %s\n", sanitizeServerText(way.Text))
	if way.Action == "put_back" {
		_, _ = fmt.Fprintf(out, "  from  %s, copied %s\n", sanitizeServerText(item.CopyVolume), dashIfEmpty(sanitizeServerText(item.CopyTakenAt)))
	}
	if way.Risk != "" {
		_, _ = fmt.Fprintf(out, "  RISK  %s\n", sanitizeServerText(way.Risk))
	}
	if leave {
		_, _ = fmt.Fprintln(out, "  the app stays stopped")
	}
}

func listInterrupted(ctx context.Context, c cliCall, prog, app string) int {
	if app != "" {
		work, err := c.client.GetInterruptedWork(ctx, app)
		if err != nil {
			return c.fail(fmt.Errorf("cut off work of %q: %w", app, err))
		}
		return c.render(work, func() {
			if work.Run != nil {
				_, _ = fmt.Fprintf(c.stdout, "last action: %s %s\n", sanitizeServerText(work.Run.State), sanitizeServerText(work.Run.Message))
			}
			if work.Busy {
				_, _ = fmt.Fprintln(c.stdout, "a move or restore of this app is running")
				return
			}
			if len(work.Items) == 0 {
				_, _ = fmt.Fprintln(c.stdout, "nothing of this app waits for a decision")
			}
			for _, it := range work.Items {
				_, _ = fmt.Fprintf(c.stdout, "%s  %s\n", sanitizeServerText(it.ID), sanitizeServerText(it.Summary))
				for _, a := range it.Actions {
					line := sanitizeServerText(a.Text)
					if a.Risk != "" {
						line += " (risk: " + sanitizeServerText(a.Risk) + ")"
					}
					_, _ = fmt.Fprintf(c.stdout, "  %s recover interrupted %s %s\n      %s\n", prog, strings.ReplaceAll(sanitizeServerText(a.Action), "_", "-"), app, line)
				}
			}
		})
	}
	list, err := c.client.ListInterruptedWork(ctx)
	if err != nil {
		return c.fail(fmt.Errorf("list cut off work: %w", err))
	}
	return c.render(list, func() {
		if len(list.Items) == 0 {
			_, _ = fmt.Fprintln(c.stdout, "no app was left stopped by a cut off move or restore")
			return
		}
		tw := tabwriter.NewWriter(termWriter(c.stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "APP\tSINCE\tWHAT HAPPENED")
		for _, it := range list.Items {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", sanitizeServerText(it.App), sanitizeServerText(it.StartedAt), sanitizeServerText(it.Summary))
		}
		_ = tw.Flush()
		_, _ = fmt.Fprintf(c.stdout, "see what can be done: %s recover interrupted list <app>\n", prog)
	})
}

// waitInterruptedRun follows this run only. Another run's record means this one's outcome is not known.
func waitInterruptedRun(ctx context.Context, c cliCall, prog, app string, run apiclient.InterruptedRun) (apiclient.InterruptedRun, error) {
	for run.State == interruptedStateRunning {
		time.Sleep(keepPollEvery)
		work, err := c.client.GetInterruptedWork(ctx, app)
		if err != nil {
			return run, fmt.Errorf("it was started but its state could not be read, see %s recover interrupted list %s: %w", prog, app, err)
		}
		if work.Run == nil || work.Run.ID != run.ID {
			return run, fmt.Errorf("the server lost track of it, see %s recover interrupted list %s", prog, app)
		}
		run = *work.Run
	}
	return run, nil
}
