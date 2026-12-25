package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsCanary(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsCanaryUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsCanaryUsage(prog))
		return exitOK
	case "start", "status", "weight", "promote", "abort":
		return runAppsCanaryVerb(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps canary subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsCanaryUsage(prog))
		return exitUsage
	}
}

func appsCanaryUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps canary start <app-name> --image <ref> [--weight 10]   run a new image beside the app and send it a share of traffic
  %[1]s apps canary start <app-name> --ref <branch|tag|commit>      build that version from the app's git source first, then send it traffic
  %[1]s apps canary start <app-name> --image <ref> --stages 10,25,50,100 [--interval 5m] [--max-error-rate 0.02] [--max-p95-ratio 1.5]
                                                                   staged canary: the control plane advances each stage and rolls back on a breach
  %[1]s apps canary start <app-name> --image <ref> --steps 10:5m,50:manual,100
                                                                   step plan: hold each weight for a duration or until you advance it
  %[1]s apps canary start <app-name> --service api --ref <branch>   one service of a repository that deploys several, the others keep running as they are
  %[1]s apps canary status <app-name>                              show the running canary, and the services --service accepts
  %[1]s apps canary weight <app-name> --weight <0-99>              change the share (0 pauses it)
  %[1]s apps canary promote <app-name>                             deploy the canary image to the app, then remove the canary
  %[1]s apps canary promote <app-name> --step                      move a staged canary past its current pause to the next step
  %[1]s apps canary abort <app-name>                               remove the canary, all traffic returns to the app

A staged canary compares the canary's 5xx rate and p95 latency with the
stable release's on every stage and rolls back by itself on a breach. Defaults
come from the APP_CANARY_* env vars or the app's strategy: canary spec block.
--service works with every verb and takes the service's name in the repository.
status shows the live comparison; promote skips the remaining stages.

One canary per app. Needs a single-replica app without a pinned host port.
An app built from source takes --ref, --stages and --steps work with it too. Traffic is split per request by weight, not per user. A canary that is
not ready receives no traffic.
`, prog)
}

func runAppsCanaryVerb(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps canary "+verb, "print the result as JSON to stdout and nothing else", stderr)
	image := fs.String("image", "", "image reference for the canary (start)")
	ref := fs.String("ref", "", "branch, tag or commit to build from the app's git source instead of an image (start)")
	service := fs.String("service", "", "one service of a repository that deploys several, by its name in the repository")
	weight := fs.Int("weight", 0, "percent of traffic for the canary, 1-99 (start, weight)")
	stages := fs.String("stages", "", "staged canary: comma separated traffic percents, such as 10,25,50,100 (start)")
	steps := fs.String("steps", "", "step plan: weight:pause pairs, such as 10:5m,50:manual,100 (start)")
	step := fs.Bool("step", false, "move to the next step instead of promoting everything (promote)")
	interval := fs.String("interval", "", "staged canary: how long each stage observes traffic, such as 5m (start)")
	maxErr := fs.Float64("max-error-rate", 0, "staged canary: roll back when the canary 5xx rate exceeds the stable release by this fraction (start)")
	maxP95 := fs.Float64("max-p95-ratio", 0, "staged canary: roll back when the canary p95 latency exceeds this multiple of the stable release (start)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps canary %s <app-name> [flags]\n\nFlags:\n", prog, verb)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	appName, ok := requireOneArg(fs, stderr, prog, "apps canary "+verb, "app name")
	if !ok {
		return exitUsage
	}
	if verb == "start" && (*image == "") == (*ref == "") {
		_, _ = fmt.Fprintf(stderr, "%s: apps canary start requires either --image or --ref\n", prog)
		return exitUsage
	}
	weightSet := false
	fs.Visit(func(f *flag.Flag) { weightSet = weightSet || f.Name == "weight" })
	if verb == "weight" && !weightSet {
		_, _ = fmt.Fprintf(stderr, "%s: apps canary weight requires --weight\n", prog)
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var (
		result canaryResource
		err    error
	)
	if *service != "" {
		if appName, err = canaryServiceApp(ctx, client, appName, *service); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("canary %s: %w", verb, err))
		}
	}
	switch verb {
	case "start":
		req := apiclient.CanaryStartRequest{Image: *image, Ref: *ref, Weight: *weight, Interval: *interval, MaxErrorRate: *maxErr, MaxP95Ratio: *maxP95}
		if req.Stages, err = parseCanaryStages(*stages); err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: apps canary start: %v\n", prog, err)
			return exitUsage
		}
		if req.Steps, err = parseCanarySteps(*steps); err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: apps canary start: %v\n", prog, err)
			return exitUsage
		}
		result, err = client.StartCanaryWith(ctx, appName, req)
	case "weight":
		result, err = client.SetCanaryWeight(ctx, appName, *weight)
	case "promote":
		if *step {
			result, err = client.AdvanceCanaryStep(ctx, appName)
		} else {
			result, err = client.PromoteCanary(ctx, appName)
		}
	case "abort":
		result, err = client.AbortCanary(ctx, appName)
	default:
		result, err = client.GetCanary(ctx, appName)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("canary %s for app %q: %w", verb, appName, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, result, func() {
		printCanary(stdout, verb, result)
		if verb == "status" {
			printCanaryServices(stdout, result.Services)
		}
	})
}

// canaryServiceApp finds the app that runs service of the repository appName belongs to.
func canaryServiceApp(ctx context.Context, client *apiclient.Client, appName, service string) (string, error) {
	state, err := client.GetCanary(ctx, appName)
	if err != nil {
		return "", fmt.Errorf("read the services of app %q: %w", appName, err)
	}
	names := make([]string, 0, len(state.Services))
	for _, s := range state.Services {
		if s.Service == service || s.Name == service {
			return s.Name, nil
		}
		names = append(names, s.Service)
	}
	if len(names) == 0 {
		return "", fmt.Errorf("app %q is not deployed from a repository with several services, leave out --service", appName)
	}
	return "", fmt.Errorf("app %q has no service %q, use one of: %s", appName, service, strings.Join(names, ", "))
}

func printCanaryServices(out io.Writer, services []apiclient.CanaryService) {
	if len(services) == 0 {
		return
	}
	_, _ = fmt.Fprintln(out, "services of this repository (pick one with --service):")
	for _, s := range services {
		note := "starts from an image"
		if s.FromGit {
			note = "builds from git"
		}
		if s.Active {
			note = "canary running"
		} else if s.Reason != "" {
			note = "not possible: " + s.Reason
		}
		_, _ = fmt.Fprintf(out, "  %s (%s): %s\n", s.Service, s.Name, note)
	}
}

func parseCanaryStages(v string) ([]int, error) {
	if strings.TrimSpace(v) == "" {
		return nil, nil
	}
	var out []int
	for _, part := range strings.Split(v, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			return nil, fmt.Errorf("--stages: %q is not a whole number", strings.TrimSpace(part))
		}
		out = append(out, n)
	}
	return out, nil
}

func parseCanarySteps(v string) ([]apiclient.CanaryStep, error) {
	if strings.TrimSpace(v) == "" {
		return nil, nil
	}
	var out []apiclient.CanaryStep
	for _, part := range strings.Split(v, ",") {
		w, pause, _ := strings.Cut(part, ":")
		n, err := strconv.Atoi(strings.TrimSpace(w))
		if err != nil {
			return nil, fmt.Errorf("--steps: %q does not start with a whole number", strings.TrimSpace(part))
		}
		out = append(out, apiclient.CanaryStep{Weight: n, Pause: strings.TrimSpace(pause)})
	}
	return out, nil
}

func printCanary(out io.Writer, verb string, r canaryResource) {
	if r.Build != nil {
		_, _ = fmt.Fprintf(out, "building %s since %s, it gets %d%% of traffic once it runs\n", r.Build.Ref, r.Build.StartedAt.Format(time.RFC3339), r.Build.Weight)
		_, _ = fmt.Fprintln(out, "follow it with apps canary status, stop it with apps canary abort")
		return
	}
	if !r.Active {
		msg := "no canary is running"
		switch verb {
		case "promote":
			msg = "promoted: the app now runs the canary image, canary removed"
		case "abort":
			msg = "canary removed, all traffic is on the app's current release"
		}
		_, _ = fmt.Fprintln(out, msg)
		if o := r.LastOutcome; o != nil && verb == "status" {
			_, _ = fmt.Fprintf(out, "last canary: %s (%s) %s\n", o.Outcome, o.Image, o.Reason)
		}
		return
	}
	_, _ = fmt.Fprintf(out, "canary:  %s\nweight:  %d%%\n", r.Image, r.Weight)
	if r.CommitSHA != "" {
		_, _ = fmt.Fprintf(out, "source:  %s at %s\n", r.Ref, r.CommitSHA)
	}
	if r.CreatedAt != nil {
		_, _ = fmt.Fprintf(out, "started: %s\n", r.CreatedAt.Format(time.RFC3339))
	}
	if !r.Staged {
		return
	}
	_, _ = fmt.Fprintf(out, "stage:   %d of %d (%v)\n", r.Stage, len(r.Stages), r.Stages)
	if r.StatusReason != "" {
		_, _ = fmt.Fprintf(out, "note:    %s\n", r.StatusReason)
	}
	if p := r.Progress; p != nil {
		_, _ = fmt.Fprintf(out, "canary:  %d requests, %.1f%% errors, p95 %.0f ms\n", p.CanaryRequests, p.CanaryErrRate*100, p.CanaryP95MS)
		_, _ = fmt.Fprintf(out, "stable:  %d requests, %.1f%% errors, p95 %.0f ms\n", p.StableRequests, p.StableErrRate*100, p.StableP95MS)
		if p.Manual {
			_, _ = fmt.Fprintf(out, "next:    %s (run apps canary promote --step)\n", p.Next)
		} else {
			_, _ = fmt.Fprintf(out, "next:    %s (%ds of %ds)\n", p.Next, p.ElapsedSecs, p.IntervalSecs)
		}
	}
}
