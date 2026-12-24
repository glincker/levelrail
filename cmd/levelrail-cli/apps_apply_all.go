package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	envApplyAllConcurrency     = "APP_APPLY_ALL_CONCURRENCY"
	defaultApplyAllConcurrency = 4
	// pendingKindEnvName is the server's kind for an env change.
	pendingKindEnvName = "env"
	// reasonRollingOut is the Ready reason of a restart that has not landed yet.
	reasonRollingOut = "RollingOut"
)

const (
	applyWaiting     = "waiting"
	applyApplied     = "applied"
	applyNothing     = "nothing_waiting"
	applyInProgress  = "in_progress"
	applyRefused     = "refused"
	applyDenied      = "denied"
	applyFailed      = "failed"
	applyUnconfirmed = "unconfirmed"
	applyNotApplied  = "not_applied"
	applyNotChecked  = "not_checked"
)

// applyAllApp never holds a value: changes carry names only.
type applyAllApp struct {
	App     string                    `json:"app"`
	Status  string                    `json:"status"`
	Since   string                    `json:"since,omitempty"`
	Changes []apiclient.PendingChange `json:"changes,omitempty"`
	Detail  string                    `json:"detail,omitempty"`
}

type applyAllResult struct {
	DryRun bool          `json:"dry_run"`
	Apps   []applyAllApp `json:"apps"`
}

type applyAll struct {
	prog           string
	client         *Client
	stdout, stderr io.Writer
	jsonOut        bool
	of             outputFlags
	dryRun, yes    bool
	timeout        time.Duration
	concurrency    int
}

func (a applyAll) run(ctx context.Context) int {
	// ref: 1a3c6a01e989
	apps, err := a.client.ListApps(ctx)
	if err != nil {
		return reportError(a.stdout, a.stderr, a.jsonOut, fmt.Errorf("list apps: %w", err))
	}
	res := applyAllResult{DryRun: a.dryRun, Apps: a.survey(ctx, apps)}
	waiting := 0
	for _, r := range res.Apps {
		if r.Status == applyWaiting {
			waiting++
		}
	}
	code := exitOK
	if waiting > 0 && !a.dryRun {
		for _, r := range res.Apps {
			a.printApp(a.stderr, r)
		}
		q := fmt.Sprintf("Restart %d app(s) one at a time to apply saved changes", waiting)
		if err := confirmAction(os.Stdin, a.stderr, q, a.yes, "--yes"); err != nil {
			return reportError(a.stdout, a.stderr, a.jsonOut, err)
		}
		code = a.applyWaiting(ctx, res.Apps)
	}
	if code == exitOK && slices.ContainsFunc(res.Apps, func(r applyAllApp) bool {
		return r.Status == applyNotChecked || r.Status == applyDenied
	}) {
		code = exitAPIError
	}
	if rc := writeScheduledTaskResult(a.stdout, a.stderr, a.of, res, func() { a.printResult(res) }); rc != exitOK {
		return rc
	}
	return code
}

// survey reads every app with bounded concurrency and keeps those with something to report.
func (a applyAll) survey(ctx context.Context, apps []apiclient.AppResource) []applyAllApp {
	all := make([]applyAllApp, len(apps))
	slots := make(chan struct{}, a.concurrency)
	var wg sync.WaitGroup
	for i, app := range apps {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			all[i] = a.check(ctx, app.Name)
		}()
	}
	wg.Wait()
	out := slices.DeleteFunc(all, func(r applyAllApp) bool { return r.Status == applyNothing })
	slices.SortFunc(out, func(x, y applyAllApp) int { return cmp.Compare(x.App, y.App) })
	return out
}

// check says what one app waits for. A read that fails is never taken as "nothing".
func (a applyAll) check(ctx context.Context, name string) applyAllApp {
	r := applyAllApp{App: name, Status: applyNotChecked}
	pending, err := a.client.GetPendingChanges(ctx, name)
	if err != nil {
		r.Detail = sanitizeServerText("could not read pending changes: " + err.Error())
		return r
	}
	if !pending.Pending {
		r.Status = applyNothing
		return r
	}
	r.Changes = pending.Changes
	for _, c := range pending.Changes {
		if c.Since != "" && (r.Since == "" || c.Since < r.Since) {
			r.Since = c.Since
		}
	}
	st, err := fetchAppStatus(ctx, a.client, name)
	if err != nil {
		r.Detail = sanitizeServerText("could not check for a rollout in progress: " + err.Error())
		return r
	}
	r.Status = applyWaiting
	for _, c := range st.Conditions {
		if c.Type == "Ready" && c.Reason == reasonRollingOut {
			r.Status, r.Detail = applyInProgress, "a restart in progress is applying it"
		}
	}
	return r
}

// applyWaiting restarts the waiting apps in order and stops at the first that is not healthy.
func (a applyAll) applyWaiting(ctx context.Context, apps []applyAllApp) int {
	code, stopped := exitOK, ""
	for i := range apps {
		if apps[i].Status != applyWaiting {
			continue
		}
		if stopped != "" {
			apps[i].Status, apps[i].Detail = applyNotApplied, "stopped after "+stopped
			continue
		}
		r, appCode := a.applyOne(ctx, apps[i].App)
		if r.Status == applyNothing || r.Status == applyNotChecked {
			r.Since, r.Changes = apps[i].Since, apps[i].Changes
		}
		apps[i] = r
		if r.Status == applyFailed || r.Status == applyUnconfirmed {
			code, stopped = appCode, sanitizeServerText(r.App)
		}
	}
	return code
}

// applyOne reads the app again first, since an earlier turn may have taken a long time.
func (a applyAll) applyOne(ctx context.Context, name string) (applyAllApp, int) {
	r := a.check(ctx, name)
	if r.Status != applyWaiting {
		return r, exitOK
	}
	end := func(status, detail string, code int) (applyAllApp, int) {
		r.Status, r.Detail = status, sanitizeServerText(detail)
		return r, code
	}
	_, _ = fmt.Fprintf(a.stderr, "applying %s, waiting up to %s for it to be healthy\n", sanitizeServerText(name), a.timeout)
	if _, err := a.client.ApplyPendingChanges(ctx, name); err != nil {
		var apiErr *apiclient.APIError
		if errors.As(err, &apiErr) {
			switch apiErr.StatusCode {
			case http.StatusConflict, http.StatusLocked: // protected environment, locked, offline or over budget
				return end(applyRefused, err.Error(), exitOK)
			case http.StatusForbidden:
				return end(applyDenied, err.Error(), exitOK)
			}
		}
		return end(applyFailed, "apply not confirmed: "+err.Error(), exitCodeForError(err))
	}
	// An env change without key names stops being pending at once, so health cannot be tied to this restart.
	if !slices.ContainsFunc(r.Changes, func(c apiclient.PendingChange) bool { return c.Kind != pendingKindEnvName || len(c.Keys) > 0 }) {
		return end(applyUnconfirmed, fmt.Sprintf("restarted, but health cannot be confirmed: check %s apps status %s", a.prog, name), exitDeployNotHealthy)
	}
	if err := a.waitHealthy(ctx, name); err != nil {
		return end(applyFailed, err.Error(), exitDeployTimeout)
	}
	return end(applyApplied, "healthy", exitOK)
}

// waitHealthy waits until nothing is pending (the new release is live) and the app is Ready.
// The apply answer names no deploy attempt, so there is none to follow.
func (a applyAll) waitHealthy(ctx context.Context, name string) error {
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	var last string
	for {
		pending, err := a.client.GetPendingChanges(ctx, name)
		switch {
		case err != nil:
			last = "could not read pending changes: " + err.Error()
		case pending.Pending:
			last = "the change is still pending"
		default:
			st, err := fetchAppStatus(ctx, a.client, name)
			if err != nil {
				last = "could not read its status: " + err.Error()
				break
			}
			last = "it is not ready"
			for _, c := range st.Conditions {
				if c.Type != "Ready" {
					continue
				}
				if c.Status == "True" {
					return nil
				}
				last = "it is not ready: " + c.Reason
			}
		}
		if planPollSleep(ctx, waitPollInterval) != nil {
			return fmt.Errorf("not healthy within %s, %s", a.timeout, last)
		}
	}
}

func (a applyAll) printApp(w io.Writer, r applyAllApp) {
	line := sanitizeServerText(r.App) + ": " + r.Status
	if len(r.Changes) > 0 {
		line += ": " + sanitizeServerText(describePendingChanges(apiclient.PendingChanges{Changes: r.Changes}))
	}
	if r.Since != "" {
		line += " (since " + sanitizeServerText(r.Since) + ")"
	}
	if r.Detail != "" {
		line += ": " + r.Detail
	}
	_, _ = fmt.Fprintln(w, line)
}

func (a applyAll) printResult(res applyAllResult) {
	if len(res.Apps) == 0 {
		_, _ = fmt.Fprintf(a.stdout, "no app has changes waiting. Shared variable changes are not seen here: use %s shared-env set ... --apply\n", a.prog)
		return
	}
	for _, r := range res.Apps {
		a.printApp(a.stdout, r)
	}
}
