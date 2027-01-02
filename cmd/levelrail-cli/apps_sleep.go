package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsSleep(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsSleepUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsSleepUsage(prog))
		return exitOK
	case "overview":
		return runAPICmd(prog, appsSleepOverviewCommand(), args[1:], stdout, stderr, lookupEnv)
	case "list":
		return runAppsSleepList(prog, args[1:], stdout, stderr, lookupEnv)
	case "suggest":
		return runAppsSleepSuggest(prog, args[1:], stdout, stderr, lookupEnv)
	case "wake-ahead":
		return runAppsSleepWakeAhead(prog, args[1:], stdout, stderr, lookupEnv)
	case "history":
		return runAppsSleepHistory(prog, args[1:], stdout, stderr, lookupEnv)
	case "enable", "disable", "status", "wake", "now":
		return runAppsSleepVerb(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps sleep subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsSleepUsage(prog))
		return exitUsage
	}
}

func appsSleepUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps sleep enable <app-name> [--after 30m] [--hold] [--waking-screen auto|never|always] [--mode deep|nap] [--port-wake|--no-port-wake] [--ignore-path /healthz]   stop the app after it has had no requests for this long
  %[1]s apps sleep disable <app-name>                never sleep (wakes the app first if it is asleep)
  %[1]s apps sleep list                              every app with sleep on, which are asleep, and the memory freed
  %[1]s apps sleep overview                          every app that has sleep on or could, with eligibility and blockers
  %[1]s apps sleep status <app-name>                 show the setting, awake or asleep since when, last slept and woke, sleeps per day, wake p50 and p95, and measured savings over 7 and 30 days
  %[1]s apps sleep suggest <app-name>                whether the app sat idle long enough to be worth sleeping, and the command to turn it on
  %[1]s apps sleep history <app-name> [--since 7d] [--limit N]   when the app slept and woke, and why
  %[1]s apps sleep wake-ahead <app-name>             repeating visit times a wake could run ahead of
  %[1]s apps sleep now <app-name>                    put the app to sleep now instead of waiting for the idle time
  %[1]s apps sleep wake <app-name>                   start a sleeping app now

A sleeping app uses no CPU. In deep mode (the default) its containers are
removed, so it uses no memory either. In nap mode (--mode nap) they are paused:
it wakes almost instantly. It keeps its memory unless the host has swap to move
it into, and other apps calling it over the private network hang until their own
timeout. The next request to its domain
wakes it. By default a browser page load waits for the app and then loads, and a
slow wake shows a "waking up" page that retries on its own. --waking-screen never
makes every request wait for the app; always shows browsers that page at once.
Off by default; --after takes 5m to 168h.
`, prog)
}

var (
	hold2 = true
	no2   = false
)

// refusalText lists why sleep was refused and the command that fixes each.
func refusalText(blockers []apiclient.SleepItem) string {
	var b strings.Builder
	b.WriteString("sleep when idle cannot be turned on:")
	for _, it := range blockers {
		fmt.Fprintf(&b, "\n  - %s: %s", it.Title, it.Detail)
		if it.Fix != nil {
			fmt.Fprintf(&b, "\n    fix: %s", it.Fix.Label)
		}
	}
	return b.String()
}

func printSleepEligibility(w io.Writer, app string, r appSleepResource) {
	_, _ = fmt.Fprintf(w, "eligible: %t\n", r.Eligible)
	for _, it := range r.Blockers {
		_, _ = fmt.Fprintf(w, "blocker: %s: %s\n", it.Title, it.Detail)
		printSleepFix(w, app, it.Fix)
	}
	for _, it := range r.Warnings {
		_, _ = fmt.Fprintf(w, "warning: %s: %s\n", it.Title, it.Detail)
		printSleepFix(w, app, it.Fix)
	}
	if len(r.PortWake.Ports) > 0 {
		_, _ = fmt.Fprintf(w, "port wake: supported=%t active=%t ports=%v\n", r.PortWake.Supported, r.PortWake.Active, r.PortWake.Ports)
	}
	a := r.Activity
	if r.Enabled && !r.Sleeping {
		_, _ = fmt.Fprintf(w, "activity: idle %ds, %d open connections\n", a.IdleForSeconds, a.OpenConnections)
		if a.LastRequestAt != nil {
			_, _ = fmt.Fprintf(w, "  last request:  %s\n", humanAgo(*a.LastRequestAt, time.Now()))
		}
		if a.LastNetworkActivityAt != nil {
			_, _ = fmt.Fprintf(w, "  last network:  %s\n", humanAgo(*a.LastNetworkActivityAt, time.Now()))
		}
		if a.HeldBy != "" {
			_, _ = fmt.Fprintf(w, "  held awake by: %s\n", a.HeldBy)
		}
		if a.WillSleepAt != nil {
			_, _ = fmt.Fprintf(w, "  will sleep at: %s\n", a.WillSleepAt.Local().Format(time.RFC3339))
		}
	}
	if r.Enabled || r.WakeTiming.Samples > 0 {
		_, _ = fmt.Fprintf(w, "wake time: %s\n", wakeTimingText(r.WakeTiming))
	}
}

// printSleepFix prints the command that applies fix, or the page for a link-only one.
func printSleepFix(w io.Writer, app string, f *apiclient.SleepFix) {
	if f == nil {
		return
	}
	switch f.Kind {
	case apiclient.SleepFixEnablePortWake:
		_, _ = fmt.Fprintf(w, "  fix: %s apps sleep enable %s --port-wake\n", cliProg, app)
	case apiclient.SleepFixSetHoldRequests:
		_, _ = fmt.Fprintf(w, "  fix: %s apps sleep enable %s --hold\n", cliProg, app)
	case apiclient.SleepFixRemovePinnedPort:
		_, _ = fmt.Fprintf(w, "  fix: %s apps exposure %s --mode proxied\n", cliProg, app)
	default:
		_, _ = fmt.Fprintf(w, "  fix: %s (%s)\n", f.Label, f.Path)
	}
}

func runAppsSleepVerb(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps sleep "+verb, "print the result as JSON to stdout and nothing else", stderr)
	after := fs.Duration("after", 30*time.Minute, "idle time before the app sleeps (enable)")
	hold := fs.Bool("hold", false, "make a request that wakes the app wait for it and be replayed, instead of showing a waking-up page (enable)")
	portWake := fs.Bool("port-wake", false, "hold the app's pinned host port while it sleeps and wake it on a connection (enable; on by default)")
	noPortWake := fs.Bool("no-port-wake", false, "do not hold pinned host ports while asleep (enable)")
	holdPages := fs.Bool("hold-pages", false, "same as --waking-screen auto, kept for scripts (enable)")
	noHoldPages := fs.Bool("no-hold-pages", false, "same as --waking-screen always, kept for scripts (enable)")
	screen := fs.String("waking-screen", "", "auto holds fast page loads, never makes every request wait for the app, always shows browsers the waking page (enable; auto by default)")
	mode := fs.String("mode", "", "deep removes the containers; nap pauses them, waking almost instantly but keeping their memory (enable; deep by default)")
	var ignore stringList
	fs.Var(&ignore, "ignore-path", "request path that never counts as traffic, such as /healthz; repeatable (enable)")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps sleep %s <app-name> [flags]\n\nFlags:\n", prog, verb))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	appName, ok := requireOneArg(fs, stderr, prog, "apps sleep "+verb, "app name")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var (
		result appSleepResource
		err    error
	)
	switch verb {
	case "enable":
		if *portWake && *noPortWake {
			_, _ = fmt.Fprintln(stderr, "--port-wake and --no-port-wake cannot be used together")
			return exitUsage
		}
		if *holdPages && *noHoldPages {
			_, _ = fmt.Fprintln(stderr, "--hold-pages and --no-hold-pages cannot be used together")
			return exitUsage
		}
		if *mode != "" && *mode != "deep" && *mode != "nap" {
			_, _ = fmt.Fprintln(stderr, "--mode must be deep or nap")
			return exitUsage
		}
		switch *screen {
		case "", "auto", "never", "always":
		default:
			_, _ = fmt.Fprintln(stderr, "--waking-screen must be auto, never or always")
			return exitUsage
		}
		if (*screen == "always" && *holdPages) || (*screen != "" && *screen != "always" && *noHoldPages) {
			_, _ = fmt.Fprintln(stderr, "--waking-screen contradicts --hold-pages or --no-hold-pages")
			return exitUsage
		}
		opts := apiclient.SleepEnableOptions{IgnorePaths: ignore, Mode: *mode, WakingScreen: *screen}
		switch {
		case *holdPages:
			opts.HoldPageLoads = &hold2
		case *noHoldPages:
			opts.HoldPageLoads = &no2
		}
		if *hold {
			opts.HoldRequests = &hold2
		}
		switch {
		case *portWake:
			opts.PortWake = &hold2
		case *noPortWake:
			opts.PortWake = &no2
		}
		minutes := int(after.Minutes())
		// The idle time is always sent, so keep the stored one unless --after is passed.
		if !flagWasSet(fs, "after") {
			cur, gerr := client.GetAppSleep(ctx, appName)
			if gerr != nil && !isAPINotFound(gerr) {
				return reportError(stdout, stderr, jsonOut, fmt.Errorf("read sleep settings of app %q: %w", appName, gerr))
			}
			if cur.IdleMinutes > 0 {
				minutes = cur.IdleMinutes
			}
		}
		result, err = client.EnableAppSleep(ctx, appName, minutes, opts)
		var apiErr *apiclient.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict {
			if cur, gerr := client.GetAppSleep(ctx, appName); gerr == nil && len(cur.Blockers) > 0 {
				err = errors.New(refusalText(cur.Blockers))
			}
		}
	case "disable":
		result, err = client.SetAppSleep(ctx, appName, 0)
	case "wake":
		result, err = client.WakeApp(ctx, appName)
	case "now":
		result, err = client.SleepAppNow(ctx, appName)
	default:
		result, err = client.GetAppSleepWithSuggestion(ctx, appName)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("sleep %s for app %q: %w", verb, appName, err))
	}
	var hist *apiclient.SleepHistory
	if verb == "status" {
		if h, herr := client.GetSleepHistory(ctx, appName, "", 1); herr == nil {
			hist = &h
		}
	}
	return writeResult(stdout, stderr, of, result, func() {
		if !result.Enabled {
			_, _ = fmt.Fprintln(stdout, "sleep: off")
			if verb == "status" {
				printSleepEligibility(stdout, appName, result)
				printSleepSavings(stdout, result)
				printSleepSuggestion(stdout, appName, result.Suggestion)
			}
			return
		}
		_, _ = fmt.Fprintf(stdout, "sleep:   after %d minutes idle\nasleep:  %t\nhold:    %t\npages:   %t\nwaking screen: %s\nmode:    %s\n", result.IdleMinutes, result.Sleeping, result.HoldRequests, result.HoldPageLoads, result.WakingScreen, result.Mode)
		if h := result.WakeHold; h != nil {
			_, _ = fmt.Fprintf(stdout, "cannot wake: %s\n", h.Detail)
		}
		if verb == "status" || verb == "enable" {
			printSleepEligibility(stdout, appName, result)
		}
		if verb == "status" {
			printSleepState(stdout, result, time.Now())
			if hist != nil {
				printSleepStatusStats(stdout, hist.Stats)
			}
			printSleepSavings(stdout, result)
		}
	})
}

type sleepSuggestResult struct {
	App        string                     `json:"app"`
	Enabled    bool                       `json:"enabled"`
	Suggestion *apiclient.SleepSuggestion `json:"suggestion"`
}

func runAppsSleepSuggest(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps sleep suggest", "print the result as JSON to stdout and nothing else", stderr)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	appName, ok := requireOneArg(fs, stderr, prog, "apps sleep suggest", "app name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	cur, err := client.GetAppSleepWithSuggestion(context.Background(), appName)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("sleep suggestion for app %q: %w", appName, err))
	}
	result := sleepSuggestResult{App: appName, Enabled: cur.Enabled, Suggestion: cur.Suggestion}
	return writeResult(stdout, stderr, of, result, func() {
		switch {
		case result.Enabled:
			_, _ = fmt.Fprintf(stdout, "sleep is already on, after %d minutes idle\n", cur.IdleMinutes)
		case result.Suggestion == nil:
			_, _ = fmt.Fprintln(stdout, "no suggestion: the app has not sat idle long enough")
		default:
			printSleepSuggestion(stdout, appName, result.Suggestion)
		}
	})
}

func runAppsSleepList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps sleep list", "print the result as JSON to stdout and nothing else", stderr)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	fleet, err := client.ListSleepFleet(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list sleeping apps: %w", err))
	}
	lastWoke := map[string]time.Time{}
	for _, a := range fleet.Apps {
		if h, herr := client.GetSleepHistory(context.Background(), a.Name, "30d", 1); herr == nil && h.Stats.LastWokeAt != nil {
			lastWoke[a.Name] = *h.Stats.LastWokeAt
		}
	}
	return writeResult(stdout, stderr, of, fleet, func() {
		if fleet.Enabled == 0 {
			_, _ = fmt.Fprintln(stdout, "no app sleeps when idle")
			return
		}
		_, _ = fmt.Fprintf(stdout, "%d of %d apps asleep, %d MiB of measured memory not in use\n", fleet.Sleeping, fleet.Enabled, fleet.ReclaimedBytes>>20)
		if s := fleet.AsleepSeconds7d; s != nil && *s > 0 {
			_, _ = fmt.Fprintf(stdout, "%s of app time asleep in the last 7 days\n", time.Duration(*s)*time.Second)
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "APP\tSTATE\tAFTER\tSINCE\tLAST WOKE\tUSUALLY WAKES")
		for _, a := range fleet.Apps {
			state, since := "awake", "-"
			if a.Sleeping {
				state = "asleep"
				if a.Since != nil {
					since = humanAgo(*a.Since, time.Now())
				}
			}
			woke := "-"
			if t, ok := lastWoke[a.Name]; ok {
				woke = humanAgo(t, time.Now())
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%d min\t%s\t%s\t%s\n", a.Name, state, a.IdleMinutes, since, woke, wakeTimingShort(a.WakeTiming))
		}
		_ = tw.Flush()
	})
}
