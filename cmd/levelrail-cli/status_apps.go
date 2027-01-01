package main

import (
	"context"
	"fmt"
	"io"
	"sort"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/clistyle"
)

const (
	// statusDeployScan is the newest deployments read in one call; apps it misses are looked up one by one.
	statusDeployScan    = 200
	statusAppDeployScan = 50
	statusAppLookups    = 8
)

type statusAppDeploy struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"`
	Commit    string    `json:"commit,omitempty"`
	Message   string    `json:"message,omitempty"`
	StartedAt time.Time `json:"started_at"`
	Reason    string    `json:"reason,omitempty"`
}

// statusAppRow is one app in "status <app>" and "status --apps", and its --json shape.
type statusAppRow struct {
	App    string `json:"app"`
	State  string `json:"state"`
	Health string `json:"health"`
	Detail string `json:"detail,omitempty"`
	// Commit is what serves traffic now, which differs from the last deploy after a failure.
	Commit     string           `json:"commit,omitempty"`
	Branch     string           `json:"branch,omitempty"`
	Image      string           `json:"image,omitempty"`
	LastDeploy *statusAppDeploy `json:"last_deploy,omitempty"`
	URL        string           `json:"url,omitempty"`
	URLs       []string         `json:"urls"`
	// InstantUndo is set for a single named app only.
	InstantUndo *apiclient.InstantUndoStatus `json:"instant_undo,omitempty"`
	Error       string                       `json:"error,omitempty"`
	// NextCommand is set when the app or its last deploy failed.
	NextCommand string `json:"next_command,omitempty"`
}

// appPublicURLs lists an app's addresses, custom domains first, then the automatic URL.
func appPublicURLs(app appResource, toURL func(string) string) []string {
	// ref: 62ca96a64b6a
	urls := []string{}
	for _, d := range app.Domains {
		urls = append(urls, toURL(d))
	}
	if app.FallbackURL != "" {
		urls = append(urls, app.FallbackURL)
	}
	return urls
}

func newStatusAppRow(app appResource, toURL func(string) string) statusAppRow {
	r := statusAppRow{App: app.Name, State: appBucket(app.Status), Health: "Unknown", Image: app.Image, URLs: appPublicURLs(app, toURL)}
	if app.Status != nil {
		r.Health, r.Detail = app.Status.Label, app.Status.Message
	}
	if len(r.URLs) > 0 {
		r.URL = r.URLs[0]
	}
	return r
}

// addDeploys fills the last deploy and the running commit from rows of this app, in any order.
func (r *statusAppRow) addDeploys(rows []apiclient.DeploymentResource) {
	var live *apiclient.DeploymentResource
	for i := range rows {
		d := &rows[i]
		if d.App != r.App {
			continue
		}
		if r.LastDeploy == nil || d.StartedAt.After(r.LastDeploy.StartedAt) {
			r.LastDeploy = &statusAppDeploy{ID: d.ID, Status: d.Status, Commit: d.CommitSHA, Message: d.CommitMessage, StartedAt: d.StartedAt, Reason: d.Reason}
		}
		if d.IsLive && (live == nil || d.StartedAt.After(live.StartedAt)) {
			live = d
		}
	}
	if live != nil {
		r.Commit, r.Branch = live.CommitSHA, live.Branch
	}
}

func collectStatusApp(ctx context.Context, client *Client, name string) (statusAppRow, error) {
	app, err := client.GetApp(ctx, name)
	if err != nil {
		return statusAppRow{}, fmt.Errorf("get app %q: %w", name, err)
	}
	r := newStatusAppRow(app, domainURLBuilder(ctx, client))
	r.InstantUndo = app.InstantUndo
	list, err := client.ListDeployments(ctx, apiclient.DeploymentListOptions{App: name, Limit: statusAppDeployScan})
	if err != nil {
		r.Error = "deploys unavailable (" + statusReason(err) + ")"
		return r, nil
	}
	r.addDeploys(list.Items)
	return r, nil
}

func collectStatusApps(ctx context.Context, client *Client) ([]statusAppRow, error) {
	apps, err := client.ListApps(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	rows := make([]statusAppRow, len(apps))
	if len(apps) == 0 {
		return rows, nil
	}
	toURL := domainURLBuilder(ctx, client)
	recent, listErr := client.ListDeployments(ctx, apiclient.DeploymentListOptions{Limit: statusDeployScan})
	var wg sync.WaitGroup
	slots := make(chan struct{}, statusAppLookups)
	for i, app := range apps {
		rows[i] = newStatusAppRow(app, toURL)
		r := &rows[i]
		if listErr != nil {
			r.Error = "deploys unavailable (" + statusReason(listErr) + ")"
			continue
		}
		r.addDeploys(recent.Items)
		// With no next page the scan was complete, so a gap is a real gap.
		if recent.NextCursor == "" || (r.LastDeploy != nil && r.Commit != "") {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			list, lerr := client.ListDeployments(ctx, apiclient.DeploymentListOptions{App: r.App, Limit: statusAppDeployScan})
			if lerr != nil {
				r.Error = "deploys unavailable (" + statusReason(lerr) + ")"
				return
			}
			r.addDeploys(list.Items)
		}()
	}
	wg.Wait()
	// Trouble first: the reason to run this is to see what needs a look.
	sort.SliceStable(rows, func(i, j int) bool {
		if a, b := rows[i].State == "failed", rows[j].State == "failed"; a != b {
			return a
		}
		return rows[i].App < rows[j].App
	})
	return rows, nil
}

func statusStatePaint(st clistyle.Styler, state, text string) string {
	switch state {
	case "running":
		return st.OK(text)
	case "failed":
		return st.Fail(text)
	}
	return st.Muted(text)
}

func appStateMark(state string) markState {
	switch state {
	case "running":
		return markOK
	case "failed":
		return markFail
	}
	return markIdle
}

func (d *statusAppDeploy) line(now time.Time) string {
	if d == nil {
		return "never"
	}
	return asciiName(d.Status, 16) + " " + statusAge(now, d.StartedAt)
}

func (r statusAppRow) fixCommand(prog string) string {
	if r.State != "failed" && (r.LastDeploy == nil || r.LastDeploy.Status != "failed") {
		return ""
	}
	return prog + " apps diagnose " + shellWord(r.App) + " --fix"
}

func (r statusAppRow) nextSteps(prog string) []string {
	var next []string
	if fix := r.fixCommand(prog); fix != "" {
		next = append(next, fix)
	}
	if d := r.LastDeploy; d != nil && d.Status == "failed" {
		next = append(next, prog+" deploys why "+shellWord(d.ID))
	}
	switch {
	case r.State == "failed":
		next = append(next, prog+" logs "+shellWord(r.App)+" --level error --since 1h")
	case r.LastDeploy == nil && r.Error == "" && r.State == "stopped":
		next = append(next, prog+" apps deploy "+shellWord(r.App)+" --latest")
	case len(r.URLs) == 0:
		next = append(next, prog+" apps domains add "+shellWord(r.App)+" DOMAIN")
	}
	return next
}

func printStatusApp(w io.Writer, st clistyle.Styler, prog string, r statusAppRow, now time.Time) {
	p := func(label, value string) { _, _ = fmt.Fprintf(w, "%-12s %s\n", label, value) }
	p("App", asciiName(r.App, statusWidth))
	health := statusStatePaint(st, r.State, asciiName(r.Health, statusWidth))
	if r.Detail != "" {
		health += "  " + asciiName(r.Detail, 2*statusWidth)
	}
	p("Health", health)
	running := shortSHA(r.Commit)
	if r.Commit == "" {
		running = "no commit recorded, image " + asciiName(orDash(r.Image), 2*statusWidth)
	} else if r.Branch != "" {
		running += " on " + asciiName(r.Branch, statusWidth)
	}
	p("Running", running)
	last := r.LastDeploy.line(now)
	if d := r.LastDeploy; d != nil {
		if d.Commit != "" {
			last += ", commit " + shortSHA(d.Commit)
		}
		last += "  (" + asciiName(d.ID, statusWidth) + ")"
		if d.Status == "failed" && d.Reason != "" {
			last += "\n" + fmt.Sprintf("%-12s %s", "", st.Fail(asciiName(d.Reason, 2*statusWidth)))
		}
	}
	if r.Error != "" {
		last = st.Muted(r.Error)
	}
	p("Last deploy", last)
	if line := instantUndoLine(r.InstantUndo); line != "" {
		p("Instant undo", line)
	}
	if len(r.URLs) == 0 {
		p("URL", "none")
	}
	for i, u := range r.URLs {
		label := ""
		if i == 0 {
			label = "URL"
		}
		p(label, u)
	}
	for _, n := range r.nextSteps(prog) {
		_, _ = fmt.Fprintf(w, "%s\n", st.Hint("next: "+n))
	}
}

func printStatusApps(w io.Writer, st clistyle.Styler, prog string, rows []statusAppRow, now time.Time) {
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(w, emptyHint("apps", "up"))
		return
	}
	table := statusTable{header: []string{"APP", "HEALTH", "COMMIT", "LAST DEPLOY", "URL"}, col: 1}
	for _, r := range rows {
		last := r.LastDeploy.line(now)
		if r.Error != "" {
			last = r.Error
		}
		table.add(appStateMark(r.State), asciiName(r.App, statusWidth), asciiName(r.Health, statusNameWidth), shortSHA(r.Commit), last, orDash(r.URL))
	}
	table.render(w, st, clistyle.UnicodeOK(clistyle.Lookup(rawLookupEnv)))
	for _, r := range rows {
		if r.State == "failed" {
			_, _ = fmt.Fprintf(w, "%s\n", st.Hint("next: "+r.fixCommand(prog)))
			return
		}
	}
}

// gateUnhealthy turns a successful read into exit 1 when --fail-on finds a failing app.
func gateUnhealthy(code int, enabled bool, rows []statusAppRow) int {
	if code != exitOK || !enabled {
		return code
	}
	for _, r := range rows {
		if r.State == "failed" {
			return exitCheckFailed
		}
	}
	return exitOK
}

// runStatusApps draws the app view: one named app, or every app when name is empty.
func runStatusApps(prog, name string, client *Client, wo *watchOpts, failUnhealthy bool, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	st := errorStyler(stdout, jsonOut)
	return wo.run(stdout, jsonOut, func() int {
		ctx := context.Background()
		if name != "" {
			row, err := collectStatusApp(ctx, client, name)
			if err != nil {
				return reportError(stdout, stderr, jsonOut, err)
			}
			row.NextCommand = row.fixCommand(prog)
			code := writeResult(stdout, stderr, of, row, func() { printStatusApp(stdout, st, prog, row, time.Now()) })
			return gateUnhealthy(code, failUnhealthy, []statusAppRow{row})
		}
		rows, err := collectStatusApps(ctx, client)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		for i := range rows {
			rows[i].NextCommand = rows[i].fixCommand(prog)
		}
		code := writeResult(stdout, stderr, of, rows, func() { printStatusApps(stdout, st, prog, rows, time.Now()) })
		return gateUnhealthy(code, failUnhealthy, rows)
	})
}
