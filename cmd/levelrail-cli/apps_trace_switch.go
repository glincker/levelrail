package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runTraceSwitch(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 75d4a904d1c7
	var o apiclient.TraceSwitchOptions
	label := "apps tracing " + verb
	flags := "  --confirm          confirm a change in a protected environment\n"
	if verb != "off" {
		flags = "  --runtime string   node, deno, bun, python, java, dotnet, go, ruby, php, rust or elixir (default: detected)\n  --endpoint string  OTLP base URL the app's container can reach (default: this API URL)\n" + flags
	}
	usage := fmt.Sprintf("Usage:\n  %s %s <app> [flags]\n\nFlags:\n%s%s", prog, label, flags, commonFlagsHelp)
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		if verb != "off" {
			fs.StringVar(&o.Runtime, "runtime", "", "app runtime")
			fs.StringVar(&o.Endpoint, "endpoint", "", "OTLP base URL")
		}
		fs.BoolVar(&o.Confirm, "confirm", false, "confirm a protected environment")
	})
	if !ok {
		return code
	}
	app, ok := requireOneArg(c.fs, stderr, prog, label, "app name")
	if !ok {
		return exitUsage
	}
	ctx := context.Background()
	var res apiclient.TraceSwitch
	var err error
	switch verb {
	case "on":
		res, err = c.client.TurnOnTraceSwitch(ctx, app, o)
	case "off":
		res, err = c.client.TurnOffTraceSwitch(ctx, app, o.Confirm)
	default:
		res, err = c.client.GetTraceSwitch(ctx, app, o)
	}
	if err != nil {
		return c.fail(fmt.Errorf("%s %q: %w", label, app, err))
	}
	return c.render(res, func() { printTraceSwitch(stdout, res) })
}

func printTraceSwitch(w io.Writer, s apiclient.TraceSwitch) {
	state := "off"
	if s.Enabled {
		state = "on"
	}
	_, _ = fmt.Fprintf(w, "tracing switch for %s: %s\nruntime: %s (%s)\nendpoint: %s\n%s\n", s.App, state, s.Runtime, s.RuntimeSource, s.Endpoint, s.Note)
	if len(s.Vars) > 0 {
		_, _ = fmt.Fprintln(w)
		tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "VARIABLE\tSTATE\tVALUE")
		for _, v := range s.Vars {
			value := v.Value
			if v.Sensitive {
				value += " (secret)"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", v.Name, strings.ReplaceAll(v.State, "_", " "), strings.TrimSpace(value))
		}
		_ = tw.Flush()
	}
	for _, b := range s.Blockers {
		_, _ = fmt.Fprintf(w, "blocked: %s\n", b.Message)
	}
	for _, warning := range s.Warnings {
		_, _ = fmt.Fprintf(w, "warning: %s\n", warning.Message)
	}
	if s.NeedsConfirm {
		_, _ = fmt.Fprintln(w, "protected environment: changes need --confirm and a deploy approval")
	}
	if len(s.Removed) > 0 {
		_, _ = fmt.Fprintf(w, "removed: %s\n", strings.Join(s.Removed, ", "))
	}
	if len(s.Kept) > 0 {
		_, _ = fmt.Fprintf(w, "kept because changed since: %s\n", strings.Join(s.Kept, ", "))
	}
	if r := s.Redeploy; r != nil {
		switch r.State {
		case "started":
			_, _ = fmt.Fprintf(w, "redeploy started %s\n", r.DeployID)
		case "pending_approval":
			_, _ = fmt.Fprintf(w, "redeploy waits for approval %s\n", r.ApprovalID)
		case "not_deployed":
			_, _ = fmt.Fprintln(w, "the app has no image yet, so this applies on its first deploy")
		default:
			_, _ = fmt.Fprintln(w, "nothing to change, no redeploy")
		}
	}
	if sp := s.Spans; sp != nil {
		if sp.Arrived {
			_, _ = fmt.Fprintf(w, "spans: arriving, last at %s\n", sp.LastSpanAt)
		} else {
			_, _ = fmt.Fprintf(w, "spans: none yet since %s\n", sp.Since)
		}
	}
}
