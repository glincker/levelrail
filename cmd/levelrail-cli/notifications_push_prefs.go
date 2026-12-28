package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
)

func pushPrefsUsage(prog string) string {
	// ref: ad4dffdcdbe4
	return fmt.Sprintf(`Usage:
  %[1]s push-subscriptions prefs [--mute-project ID]... [--unmute-project ID]... [--min-severity all|warning|critical] [--mute-event KIND]... [--unmute-event KIND]... [flags]

Show or change which browser pushes you get. Deploy approvals and notices sent
only to you are never muted.

Flags:
  --mute-project string     stop pushes about this project, repeatable
  --unmute-project string   get pushes about this project again, repeatable
  --min-severity string     lowest alert severity to push: all, warning or critical
  --mute-event string       stop pushes of this kind: alert, deploy, pipeline, form or server, repeatable
  --unmute-event string     get pushes of this kind again, repeatable
  --token string            API token (default: %[2]s env var, then the credentials file)
  --api-url string          control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string          named credentials profile to read
  --json                    print the result as JSON to stdout, nothing else
  -h, --help                show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// runPushPrefs implements "push-subscriptions prefs".
func runPushPrefs(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "push-subscriptions prefs"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var mute, unmute, muteEvents, unmuteEvents repeatedFlag
	var minSeverity string
	fs.Var(&mute, "mute-project", "stop pushes about this project, repeatable")
	fs.Var(&unmute, "unmute-project", "get pushes about this project again, repeatable")
	fs.StringVar(&minSeverity, "min-severity", "", "all, warning or critical")
	fs.Var(&muteEvents, "mute-event", "stop pushes of this kind, repeatable")
	fs.Var(&unmuteEvents, "unmute-event", "get pushes of this kind again, repeatable")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, pushPrefsUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	prefs, err := client.GetPushPreferences(ctx)
	if err != nil {
		return fail(err)
	}
	if len(mute) > 0 || len(unmute) > 0 || len(muteEvents) > 0 || len(unmuteEvents) > 0 || minSeverity != "" {
		prefs.MutedEvents = append(prefs.MutedEvents, muteEvents...)
		prefs.MutedEvents = slices.DeleteFunc(prefs.MutedEvents, func(e string) bool { return slices.Contains(unmuteEvents, e) })
		prefs.MutedProjects = append(prefs.MutedProjects, mute...)
		prefs.MutedProjects = slices.DeleteFunc(prefs.MutedProjects, func(id string) bool { return slices.Contains(unmute, id) })
		switch minSeverity {
		case "":
		case "all":
			prefs.MinSeverity = ""
		default:
			prefs.MinSeverity = minSeverity
		}
		if prefs, err = client.SetPushPreferences(ctx, prefs); err != nil {
			return fail(err)
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, prefs, func() {
		level := prefs.MinSeverity
		if level == "" {
			level = "all"
		}
		muted := strings.Join(prefs.MutedProjects, ", ")
		if muted == "" {
			muted = "none"
		}
		events := strings.Join(prefs.MutedEvents, ", ")
		if events == "" {
			events = "none"
		}
		_, _ = fmt.Fprintf(stdout, "minimum severity: %s\nmuted projects: %s\nmuted events: %s\n", level, muted, events)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
