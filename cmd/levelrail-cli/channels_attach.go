package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
)

const defaultAttachConcurrency = 4

const (
	attachToAdd        = "to_add"
	attachAdded        = "added"
	attachAlreadyThere = "already_there"
	attachSwitchedOff  = "switched_off"
	attachOtherProject = "other_project"
	attachRefused      = "refused"
	attachUnclear      = "unclear"
	attachNotChecked   = "not_checked"
	attachNotTried     = "not_tried"
)

const attachSwitchedOffDetail = "its target for this channel is switched off, left that way"

var (
	// The server only lets the preview system create names of this shape.
	attachPreviewName = regexp.MustCompile(`^.+-pr-[0-9]+(-.+)?$`)
	// Channel destinations are secrets, so no address in server text is printed.
	attachURL = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^\s"']+`)
)

func attachScrub(s string) string {
	// ref: 6bdb4acfb5fa
	return attachURL.ReplaceAllString(sanitizeServerText(s), "[address hidden]")
}

type attachApp struct {
	App    string `json:"app"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type attachChannel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type attachResult struct {
	DryRun          bool          `json:"dry_run"`
	Channel         attachChannel `json:"channel"`
	Apps            []attachApp   `json:"apps"`
	PreviewsLeftOut int           `json:"previews_left_out"`
	Rerun           string        `json:"rerun"`
}

type attachSelection struct {
	all     bool
	project string
	apps    stringList
}

type channelAttach struct {
	client      *Client
	stderr      io.Writer
	channel     notificationChannelResource
	sel         attachSelection
	concurrency int
}

func runChannelsAttach(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "channels attach", "print one JSON document to stdout and nothing else", stderr)
	var sel attachSelection
	var dryRun, yes bool
	var concurrency int
	fs.BoolVar(&sel.all, "all", false, "every app you can see, preview apps left out")
	fs.StringVar(&sel.project, "project", "", "every app you can see in this project (id), preview apps left out")
	fs.Var(&sel.apps, "app", "one app by name, repeatable")
	fs.BoolVar(&dryRun, "dry-run", false, "print the plan and change nothing")
	fs.BoolVar(&yes, "yes", false, "do not ask for confirmation")
	fs.IntVar(&concurrency, "concurrency", defaultAttachConcurrency, "how many apps are read at once for the plan")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, channelsAttachUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	ref, ok := requireOneArg(fs, stderr, prog, "channels attach", "channel id or name")
	if !ok {
		return exitUsage
	}
	chosen := 0
	for _, set := range []bool{sel.all, sel.project != "", len(sel.apps) > 0} {
		if set {
			chosen++
		}
	}
	if chosen != 1 {
		return reportError(stdout, stderr, jsonOut, newValidationError("pass exactly one of --all, --project ID or --app NAME"))
	}
	if concurrency < 1 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--concurrency must be at least 1"))
	}

	ctx := context.Background()
	a := channelAttach{
		client:      apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv),
		stderr:      stderr,
		sel:         sel,
		concurrency: concurrency,
	}
	var err error
	if a.channel, err = a.findChannel(ctx, ref); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	res := attachResult{
		DryRun:  dryRun,
		Channel: attachChannel{ID: sanitizeServerText(a.channel.ID), Name: attachScrub(a.channel.Name), Kind: sanitizeServerText(a.channel.Kind)},
		Rerun:   a.rerun(prog),
	}
	if res.Apps, res.PreviewsLeftOut, err = a.plan(ctx); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	toAdd := 0
	for _, r := range res.Apps {
		if r.Status == attachToAdd {
			toAdd++
		}
	}
	if toAdd > 0 && !dryRun {
		printAttach(stderr, res)
		q := fmt.Sprintf("Send a test message, then add deploy messages to %d app(s)", toAdd)
		if err := confirmAction(os.Stdin, stderr, q, yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		if err := a.client.TestExistingNotificationChannel(ctx, a.channel.ID); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("test message failed, nothing was changed: %w", attachSafeError(err)))
		}
		a.apply(ctx, res.Apps)
	}

	if rc := writeScheduledTaskResult(stdout, stderr, of, res, func() { printAttach(stdout, res) }); rc != exitOK {
		return rc
	}
	if slices.ContainsFunc(res.Apps, func(r attachApp) bool {
		return r.Status == attachRefused || r.Status == attachUnclear || r.Status == attachNotChecked || r.Status == attachNotTried
	}) {
		return exitAPIError
	}
	return exitOK
}

// attachSafeError keeps the error class for the exit code and drops any address.
func attachSafeError(err error) error {
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		return &apiError{StatusCode: apiErr.StatusCode, Message: attachScrub(apiErr.Message), Code: apiErr.Code}
	}
	return errors.New(attachScrub(err.Error()))
}

func (a channelAttach) findChannel(ctx context.Context, ref string) (notificationChannelResource, error) {
	var none notificationChannelResource
	channels, err := a.client.ListNotificationChannels(ctx)
	if err != nil {
		return none, fmt.Errorf("list channels: %w", attachSafeError(err))
	}
	var found []notificationChannelResource
	for _, c := range channels {
		if c.ID == ref {
			found = []notificationChannelResource{c}
			break
		}
		if c.Name == ref {
			found = append(found, c)
		}
	}
	switch {
	case len(found) == 0:
		return none, newValidationError("unknown channel %q: see \"channels list\"", attachScrub(ref))
	case len(found) > 1:
		return none, newValidationError("%d channels are named %q: pass the id", len(found), attachScrub(ref))
	case !found[0].Enabled:
		return none, newValidationError("channel %q is switched off, so it would send nothing: enable it first", attachScrub(found[0].Name))
	}
	return found[0], nil
}

func (a channelAttach) rerun(prog string) string {
	parts := []string{prog, "channels", "attach", a.channel.ID}
	switch {
	case a.sel.all:
		parts = append(parts, "--all")
	case a.sel.project != "":
		parts = append(parts, "--project", a.sel.project)
	default:
		for _, n := range a.sel.apps {
			parts = append(parts, "--app", n)
		}
	}
	return sanitizeServerText(strings.Join(parts, " "))
}

// plan lists every selected app with what would happen to it.
func (a channelAttach) plan(ctx context.Context) ([]attachApp, int, error) {
	apps, err := a.client.ListApps(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("list apps: %w", err)
	}
	projects := make(map[string]string, len(apps))
	var names []string
	previews := 0
	for _, app := range apps {
		projects[app.Name] = app.ProjectID
		if !a.sel.all && (a.sel.project == "" || app.ProjectID != a.sel.project) {
			continue
		}
		if attachPreviewName.MatchString(app.Name) {
			previews++
			continue
		}
		names = append(names, app.Name)
	}
	if len(a.sel.apps) > 0 {
		names = slices.Clone(a.sel.apps)
	}
	slices.Sort(names)
	names = slices.Compact(names)
	if a.sel.project != "" && len(names) == 0 {
		return nil, 0, newValidationError("no app you can see is in project %q", a.sel.project)
	}

	out := make([]attachApp, len(names))
	errs := make([]error, len(names))
	slots := make(chan struct{}, a.concurrency)
	var wg sync.WaitGroup
	for i, name := range names {
		project, seen := projects[name]
		switch {
		case !seen:
			out[i] = attachApp{App: name, Status: attachRefused, Detail: "not an app you can see"}
		case a.channel.ProjectID != "" && project != a.channel.ProjectID:
			out[i] = attachApp{App: name, Status: attachOtherProject, Detail: "this channel serves only apps of its own project"}
			if len(a.sel.apps) > 0 {
				out[i].Status = attachRefused
			}
		default:
			slots <- struct{}{}
			wg.Add(1)
			go func() {
				defer func() { <-slots; wg.Done() }()
				out[i], errs[i] = a.check(ctx, name)
			}()
		}
	}
	wg.Wait()
	for _, err := range errs {
		var apiErr *apiError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnauthorized {
			return nil, 0, fmt.Errorf("read deploy notify targets: %w", attachSafeError(err))
		}
	}
	slices.SortStableFunc(out, func(x, y attachApp) int { return cmp.Compare(x.App, y.App) })
	return out, previews, nil
}

// check reads one app's targets. A failed read is never taken as "not connected".
func (a channelAttach) check(ctx context.Context, name string) (attachApp, error) {
	r := attachApp{App: name, Status: attachToAdd}
	targets, err := a.client.ListDeployNotifyTargets(ctx, name)
	if err != nil {
		r.Status, r.Detail = attachNotChecked, attachScrub("could not read its targets: "+err.Error())
		return r, err
	}
	for _, t := range targets {
		if t.ChannelID != a.channel.ID {
			continue
		}
		if t.Enabled {
			return attachApp{App: name, Status: attachAlreadyThere}, nil
		}
		r.Status, r.Detail = attachSwitchedOff, attachSwitchedOffDetail
	}
	return r, nil
}

// apply adds the targets one app at a time and stops at a failure that would repeat.
func (a channelAttach) apply(ctx context.Context, apps []attachApp) {
	stopped := ""
	for i := range apps {
		if apps[i].Status != attachToAdd {
			continue
		}
		if stopped != "" {
			apps[i].Status, apps[i].Detail = attachNotTried, "stopped after "+stopped
			continue
		}
		r, err := a.addOne(ctx, apps[i].App)
		apps[i] = r
		if attachWouldRepeat(err) {
			stopped = sanitizeServerText(r.App)
		}
		_, _ = fmt.Fprintln(a.stderr, attachLine(r))
	}
}

// A 403 without a code is about this app (policy or team role), one with a code is about the account.
func attachWouldRepeat(err error) bool {
	var apiErr *apiError
	if !errors.As(err, &apiErr) {
		return false
	}
	switch apiErr.StatusCode {
	case http.StatusUnauthorized, http.StatusTooManyRequests, http.StatusNotImplemented:
		return true
	case http.StatusForbidden:
		return apiErr.Code != ""
	}
	return false
}

// addOne reads again right before the create, because a second create makes a duplicate.
func (a channelAttach) addOne(ctx context.Context, name string) (attachApp, error) {
	r, err := a.check(ctx, name)
	if r.Status != attachToAdd {
		return r, err
	}
	_, err = a.client.CreateDeployNotifyTarget(ctx, name, createDeployNotifyTargetRequest{ChannelID: a.channel.ID, Enabled: true})
	if err == nil {
		r.Status = attachAdded
		return r, nil
	}
	var apiErr *apiError
	if errors.As(err, &apiErr) && (apiErr.StatusCode < http.StatusInternalServerError || apiErr.StatusCode == http.StatusNotImplemented) {
		r.Status, r.Detail = attachRefused, attachScrub(apiErr.Message)
		return r, err
	}
	// The create may have landed: read, never send it a second time.
	after, readErr := a.check(ctx, name)
	if after.Status == attachAlreadyThere {
		return attachApp{App: name, Status: attachAdded, Detail: "confirmed by reading again"}, readErr
	}
	r.Status, r.Detail = attachUnclear, attachScrub("not sent again: "+err.Error())
	return r, readErr
}

func attachLine(r attachApp) string {
	line := sanitizeServerText(r.App) + ": " + r.Status
	if r.Detail != "" {
		line += ": " + r.Detail
	}
	return line
}

func printAttach(w io.Writer, res attachResult) {
	_, _ = fmt.Fprintf(w, "deploy messages to channel %q (%s), apps you can see:\n", res.Channel.Name, res.Channel.Kind)
	if len(res.Apps) == 0 {
		_, _ = fmt.Fprintln(w, "no apps selected")
	}
	for _, r := range res.Apps {
		_, _ = fmt.Fprintln(w, attachLine(r))
	}
	if res.PreviewsLeftOut > 0 {
		_, _ = fmt.Fprintf(w, "%d preview app(s) left out\n", res.PreviewsLeftOut)
	}
	_, _ = fmt.Fprintf(w, "apps created later are not covered, run again: %s\n", res.Rerun)
}

func channelsAttachUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s channels attach <channel> --all | --project ID | --app NAME [--app NAME] [flags]

Sends deploy messages of many apps to one connected channel. Apps that
already have it are left alone, other channels are kept. A test message is
sent first; if it fails, nothing changes. Alert rules are not touched.

Flags:
  --all                     every app you can see, preview apps left out
  --project string          every app you can see in this project (id)
  --app string              one app by name, repeatable
  --dry-run                 print the plan and change nothing
  --yes                     do not ask for confirmation
  --concurrency int         how many apps are read at once for the plan (default %[6]d)
  --token string            API token (default: %[2]s env var, then the credentials file)
  --api-url string          control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string          named credentials profile to read (overrides %[5]s, default "default")
  --json                    print one JSON document to stdout, nothing else
  --output string           output format: json, ndjson, yaml, table, wide, text or name
  --query string            JMESPath expression to filter the result before printing
  -h, --help                show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, envProfile, defaultAttachConcurrency)
}
