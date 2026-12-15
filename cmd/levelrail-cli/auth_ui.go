package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func authUIUsage(prog string) string {
	// ref: 4c650eb25c6a
	return fmt.Sprintf(`Usage:
  %[1]s auth ui mode get [flags]              show your own usage mode
  %[1]s auth ui mode set <mode> [flags]       server, home, hybrid or computer
  %[1]s auth ui mode reset [flags]            follow the instance setting ui.mode
  %[1]s auth ui layout get [flags]            show your saved sidebar, pins and cards
  %[1]s auth ui layout set --file <f|-> [flags]  save a layout JSON document
  %[1]s auth ui layout reset [flags]          back to the mode's layout
  %[1]s auth ui view-mode get [flags]         show your saved dashboard or canvas view per surface
  %[1]s auth ui view-mode set <project|infra> <dashboard|canvas> [flags]
  %[1]s auth ui view-mode reset [flags]       back to the dashboard view

Takes --token, --api-url, --profile, --json, --output and --query like other commands.
`, prog)
}

func runAuthUI(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		_, _ = fmt.Fprint(stdout, authUIUsage(prog))
		return exitOK
	}
	var what, verb string
	if len(args) > 1 {
		switch args[0] {
		case "mode", "layout", "view-mode":
			what = args[0]
		}
		switch args[1] {
		case "get", "set", "reset":
			verb = args[1]
		}
	}
	if what == "" || verb == "" {
		_, _ = fmt.Fprint(stderr, authUIUsage(prog))
		return exitUsage
	}
	name := "auth ui " + what + " " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, name, "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, authUIUsage(prog)) }
	file := fs.String("file", "", "layout JSON file, or - for stdin")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[2:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	var mode, surface string
	var doc json.RawMessage
	if verb == "set" && what == "mode" {
		if len(fs.Args()) != 1 {
			_, _ = fmt.Fprintf(stderr, "%s: %s needs one mode\n", prog, name)
			return exitUsage
		}
		mode = fs.Args()[0]
	}
	if verb == "set" && what == "view-mode" {
		if len(fs.Args()) != 2 {
			_, _ = fmt.Fprintf(stderr, "%s: %s needs a surface (project or infra) and a mode (dashboard or canvas)\n", prog, name)
			return exitUsage
		}
		surface, mode = fs.Args()[0], fs.Args()[1]
	}
	if verb == "set" && what == "layout" {
		raw, err := readAppearanceInput(*file, stdin)
		if err != nil || !json.Valid(raw) {
			_, _ = fmt.Fprintf(stderr, "%s: %s needs --file with a JSON document\n", prog, name)
			return exitUsage
		}
		doc = raw
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var out any
	var text string
	var err error
	if what == "mode" {
		call := client.GetMeUIMode
		switch verb {
		case "set":
			call = func(ctx context.Context) (apiclient.MeUIMode, error) { return client.SetMeUIMode(ctx, mode) }
		case "reset":
			call = client.ResetMeUIMode
		}
		r, e := call(ctx)
		out, err, text = r, e, "No mode of your own; the instance setting applies."
		if r.Mode != nil {
			text = *r.Mode
		}
	} else if what == "view-mode" {
		call := client.GetMeViewMode
		switch verb {
		case "set":
			call = func(ctx context.Context) (apiclient.MeViewMode, error) {
				return client.SetMeViewMode(ctx, surface, mode)
			}
		case "reset":
			call = client.ResetMeViewMode
		}
		r, e := call(ctx)
		out, err = r, e
		text = "project: " + orDefaultView(r.Project) + "\ninfra: " + orDefaultView(r.Infra)
	} else {
		call := client.GetMeLayout
		switch verb {
		case "set":
			call = func(ctx context.Context) (apiclient.MeLayout, error) { return client.SetMeLayout(ctx, doc) }
		case "reset":
			call = client.ResetMeLayout
		}
		r, e := call(ctx)
		out, err, text = r, e, "No saved layout; the mode's layout applies."
		if len(r.Layout) > 0 && string(r.Layout) != "null" {
			text = string(r.Layout)
		}
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, out, func() { _, _ = fmt.Fprintln(stdout, text) })
}

func orDefaultView(m string) string {
	if m == "" {
		return "dashboard (default)"
	}
	return m
}
