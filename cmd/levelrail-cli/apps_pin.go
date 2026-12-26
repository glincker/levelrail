package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"slices"
)

// runAppsPin implements "apps pin|unpin <name>": pins live in the caller's own
// saved layout, the same document the dashboard reads.
func runAppsPin(prog string, pin bool, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 91384947bbf7
	verb := "apps pin"
	if !pin {
		verb = "apps unpin"
	}
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, verb, "print the result as JSON", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s <name> [flags]\n\nPinned apps lead the apps list and the command palette, for your account only.\n\nFlags:\n", prog, verb)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, verb, "app name")
	if !ok {
		return exitUsage
	}
	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s %q: %w", verb, name, err))
	}
	if pin {
		if _, err := client.GetApp(ctx, name); err != nil {
			return fail(err)
		}
	}
	current, err := client.GetMeLayout(ctx)
	if err != nil {
		return fail(err)
	}
	doc, changed, err := withAppPin(current.Layout, name, pin)
	if err != nil {
		return fail(err)
	}
	if changed {
		if _, err := client.SetMeLayout(ctx, doc); err != nil {
			return fail(err)
		}
	}
	result := map[string]any{"app": name, "pinned": pin, "changed": changed}
	return writeScheduledTaskResult(stdout, stderr, of, result, func() {
		state := "pinned"
		if !pin {
			state = "unpinned"
		}
		_, _ = fmt.Fprintf(stdout, "%s: %s\n", name, state)
	})
}

// withAppPin adds or removes the app's page in the layout and keeps every other field as it was.
func withAppPin(layout json.RawMessage, name string, pin bool) (json.RawMessage, bool, error) {
	doc := map[string]json.RawMessage{}
	if len(layout) > 0 && string(layout) != "null" {
		if err := json.Unmarshal(layout, &doc); err != nil {
			return nil, false, fmt.Errorf("read saved layout: %w", err)
		}
	}
	type page struct {
		Path  string `json:"path"`
		Title string `json:"title"`
	}
	var pages []page
	if raw, ok := doc["pages"]; ok {
		if err := json.Unmarshal(raw, &pages); err != nil {
			return nil, false, fmt.Errorf("read saved pins: %w", err)
		}
	}
	path := "/apps/" + url.PathEscape(name)
	at := slices.IndexFunc(pages, func(p page) bool { return p.Path == path })
	switch {
	case pin && at < 0:
		pages = append(pages, page{Path: path, Title: name})
	case !pin && at >= 0:
		pages = slices.Delete(pages, at, at+1)
	default:
		return layout, false, nil
	}
	encoded, err := json.Marshal(pages)
	if err != nil {
		return nil, false, err
	}
	doc["v"], doc["pages"] = json.RawMessage("1"), encoded
	out, err := json.Marshal(doc)
	return out, true, err
}
