package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	psetHookMissing     = "webhook_missing"
	psetHookFailed      = "webhook_failed"
	psetHookUnreachable = "webhook_unreachable"
	psetHookDeliveries  = "webhook_delivery_failing"
	psetHookConnection  = "git_connection_broken"

	psetRepaired    = "repaired"
	psetHealthy     = "already_ok"
	psetFailed      = "failed"
	psetRegistering = "registering"
	// A hook is there, but nobody read its secret or events.
	psetUnproven = "hook_exists"

	psetUnprovenDetail = "hook exists, not proven: check its secret and events at the provider"

	psetStateMissing = "missing"
)

// psetSource is the part of a git source this command reads. The secret is never decoded.
type psetSource struct {
	URLWarning   string `json:"webhook_url_warning"`
	Registration *struct {
		State             string `json:"state"`
		Error             string `json:"error"`
		MissingPermission string `json:"missing_permission"`
	} `json:"webhook_registration"`
	Connection *struct {
		State  string `json:"state"`
		Detail string `json:"detail"`
	} `json:"connection"`
	Poll *struct {
		Enabled       bool   `json:"enabled"`
		LastWebhookAt string `json:"last_webhook_at"`
	} `json:"poll"`
}

type psetDelivery struct {
	SignatureValid bool   `json:"signature_valid"`
	StatusCode     int    `json:"status_code"`
	Error          string `json:"error"`
	ReceivedAt     string `json:"received_at"`
}

type psetHook struct {
	App        string
	Code       string
	Detail     string
	Repairable bool
	// Polled means a push still deploys, only later.
	Polled bool
}

func (h psetHook) finding(prog, projectID string) psetFinding {
	// ref: a9c351bb9abc
	f := psetFinding{Code: h.Code, App: h.App, Detail: h.Detail, Why: "a push does not deploy this app"}
	switch {
	case h.Repairable:
		f.Fix = fmt.Sprintf("%s projects repair-webhooks %s", prog, projectID)
	case h.Code == psetHookUnreachable:
		f.Why = "the git provider cannot reach this control plane; set its public URL first"
		f.Fix = fmt.Sprintf("%s apps git-source webhook %s", prog, h.App)
	case h.Code == psetHookDeliveries:
		f.Why = "the latest delivery was rejected, so that push may not have deployed"
		f.Fix = fmt.Sprintf("%s apps webhook-deliveries list %s", prog, h.App)
	case h.Code == psetHookConnection:
		f.Why = "reconnect the git account in the dashboard; until then the repository cannot be read"
	}
	if h.Polled && h.Code != psetHookConnection {
		f.Why = "a push deploys this app only by polling"
		if h.Code == psetHookUnreachable {
			f.Why += "; the git provider cannot reach this control plane, set its public URL first"
		}
	}
	return f
}

func psetSourcePath(app string) string {
	return "/api/v1/apps/" + apiclient.PathEscape(app) + "/git-source"
}

// psetClassify returns nil for a source whose webhook shows no problem.
func psetClassify(app string, s psetSource) *psetHook {
	h := &psetHook{App: sanitizeServerText(app), Polled: s.Poll != nil && s.Poll.Enabled}
	switch {
	case s.Connection != nil && s.Connection.State != "" && s.Connection.State != "ok":
		h.Code, h.Detail = psetHookConnection, sanitizeServerText(s.Connection.Detail)
	case s.Registration == nil:
		return nil
	case s.URLWarning != "":
		if s.Registration.State != psetFailed && s.Registration.State != psetStateMissing {
			return nil
		}
		h.Code, h.Detail = psetHookUnreachable, "the webhook address is not reachable from a git host"
	case s.Registration.State == psetFailed:
		h.Code, h.Detail, h.Repairable = psetHookFailed, sanitizeServerText(s.Registration.Error), true
		if p := s.Registration.MissingPermission; p != "" {
			h.Detail += " (grant " + sanitizeServerText(p) + " at the git provider first)"
		}
	// A hook added by hand is never recorded, a delivery proves it is there.
	case s.Registration.State == psetStateMissing && (s.Poll == nil || s.Poll.LastWebhookAt == ""):
		h.Code, h.Detail, h.Repairable = psetHookMissing, "no webhook was registered and no delivery arrived", true
	default:
		return nil
	}
	return h
}

func psetReadSource(ctx context.Context, c *Client, app string) (psetSource, error) {
	var s psetSource
	err := psetRawJSON(ctx, c, http.MethodGet, psetSourcePath(app), nil, &s)
	return s, err
}

// psetAccountStop is a refusal that is about the caller, not about one app.
func psetAccountStop(err error) bool { return pnmStopsRead(err) }

// psetWebhooks reads the git webhook of every app of a project, one app at a time.
func psetWebhooks(ctx context.Context, c *Client, projectID string) ([]psetHook, []string, error) {
	apps, err := c.ListProjectApps(ctx, projectID)
	if err != nil {
		return nil, nil, fmt.Errorf("list apps: %w", err)
	}
	var sources []struct {
		ServiceName string `json:"service_name"`
	}
	if err := psetRawJSON(ctx, c, http.MethodGet, "/api/v1/apps/git-sources", nil, &sources); err != nil {
		return nil, nil, fmt.Errorf("list git sources: %w", err)
	}
	connected := map[string]bool{}
	for _, s := range sources {
		connected[s.ServiceName] = true
	}
	var out []psetHook
	var notes []string
	for _, a := range apps {
		if !connected[a.Name] {
			continue
		}
		name := sanitizeServerText(a.Name)
		s, err := psetReadSource(ctx, c, a.Name)
		if err != nil {
			if psetAccountStop(err) {
				return nil, nil, fmt.Errorf("read git source of %s: %w", name, err)
			}
			notes = append(notes, fmt.Sprintf("the webhook of %s could not be read: %s", name, psetDetail(err)))
			continue
		}
		if h := psetClassify(a.Name, s); h != nil {
			out = append(out, *h)
			continue
		}
		var deliveries []psetDelivery
		if err := psetRawJSON(ctx, c, http.MethodGet, "/api/v1/apps/"+apiclient.PathEscape(a.Name)+"/webhook-deliveries", nil, &deliveries); err != nil {
			if psetAccountStop(err) {
				return nil, nil, fmt.Errorf("read deliveries of %s: %w", name, err)
			}
			notes = append(notes, fmt.Sprintf("the deliveries of %s could not be read: %s", name, psetDetail(err)))
			continue
		}
		if len(deliveries) == 0 {
			continue
		}
		last := slices.MaxFunc(deliveries, func(x, y psetDelivery) int { return psetCompareTime(x.ReceivedAt, y.ReceivedAt) })
		if !last.SignatureValid || last.StatusCode >= http.StatusBadRequest {
			detail := fmt.Sprintf("the latest delivery got status %d", last.StatusCode)
			if !last.SignatureValid {
				detail = "the latest delivery had a wrong signature"
			}
			out = append(out, psetHook{App: name, Code: psetHookDeliveries, Detail: detail, Polled: s.Poll != nil && s.Poll.Enabled})
		}
	}
	return out, notes, nil
}

type psetRepair struct {
	App    string `json:"app"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`

	name string
}

type psetRepairResult struct {
	DryRun  bool         `json:"dry_run"`
	Project psetProject  `json:"project"`
	Apps    []psetRepair `json:"apps"`
	Notes   []string     `json:"notes,omitempty"`
}

// psetOutcome reads what the server recorded for a source after a registration.
func psetOutcome(s psetSource) (string, string) {
	if s.Registration == nil {
		return psetUnclear, "the server recorded no outcome"
	}
	switch s.Registration.State {
	case "registered":
		return psetRepaired, ""
	case "found":
		return psetUnproven, psetUnprovenDetail
	case psetRegistering:
		return psetRegistering, "a registration is already running, check again shortly"
	case psetFailed:
		return psetFailed, sanitizeServerText(s.Registration.Error)
	}
	return psetUnclear, "the webhook is still not registered"
}

func psetRepairOne(ctx context.Context, c *Client, it *psetRepair) (stop bool) {
	cur, err := psetReadSource(ctx, c, it.name)
	if err != nil {
		it.Status, it.Detail = psetNotChecked, psetDetail(err)
		return psetAccountStop(err)
	}
	if h := psetClassify(it.name, cur); h == nil {
		it.Status, it.Detail = psetHealthy, ""
		return false
	} else if !h.Repairable {
		it.Status, it.Detail = psetStale, h.Detail
		return false
	}
	var after psetSource
	err = psetRawJSON(ctx, c, http.MethodPost, psetSourcePath(it.name)+"/webhook/register", nil, &after)
	if err == nil {
		it.Status, it.Detail = psetOutcome(after)
		return false
	}
	var apiErr *apiError
	if errors.As(err, &apiErr) && apiErr.StatusCode < http.StatusInternalServerError {
		it.Status, it.Detail = psetRefused, psetDetail(err)
		return psetAccountStop(err)
	}
	it.Status, it.Detail = psetUnclear, psetDetail(err)
	if got, readErr := psetReadSource(ctx, c, it.name); readErr == nil {
		switch status, detail := psetOutcome(got); status {
		case psetRepaired:
			it.Status, it.Detail = status, "the answer was lost, reading it back shows the webhook"
		case psetUnproven:
			it.Status, it.Detail = status, detail
		}
	}
	return false
}

func psetPrintRepair(out io.Writer, res psetRepairResult) {
	if len(res.Apps) == 0 {
		_, _ = fmt.Fprintf(out, "%s: no webhook to repair\n", res.Project.Name)
	}
	for _, a := range res.Apps {
		_, _ = fmt.Fprintf(out, "%s [%s] %s\n", a.App, a.Status, a.Detail)
	}
	for _, n := range res.Notes {
		_, _ = fmt.Fprintf(out, "note: %s\n", n)
	}
}

func runProjectsRepairWebhooks(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "projects repair-webhooks"
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, label, "print one JSON document to stdout and nothing else", stderr)
	var dryRun, yes bool
	fs.BoolVar(&dryRun, "dry-run", false, "list the apps and change nothing")
	fs.BoolVar(&yes, "yes", false, "do not ask for confirmation")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s projects repair-webhooks <project> [--dry-run] [--yes] [flags]\n\nRegisters the push webhook again for the apps of a project where it is\nmissing or failed, one app at a time.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	token, apiURL, profile, jsonOut, of, code, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return code
	}
	rest, ok := requireArgs(fs, stderr, prog, label, "a project", 1)
	if !ok {
		return exitUsage
	}
	ctx := context.Background()
	c := apiClientFromFlags(prog, apiURL, token, profile, lookupEnv)
	apiclient.WithRetry(apiclient.RetryPolicy{})(c)
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, pnmSafeError(err)))
	}
	id := resolveProjectID(c, rest[0])
	p, err := c.GetProject(ctx, id)
	if err != nil {
		return fail(err)
	}
	hooks, notes, err := psetWebhooks(ctx, c, id)
	if err != nil {
		return fail(err)
	}
	res := psetRepairResult{DryRun: dryRun, Project: psetProject{ID: p.ID, Name: sanitizeServerText(p.Name)}, Apps: []psetRepair{}, Notes: notes}
	for _, h := range hooks {
		if h.Repairable {
			res.Apps = append(res.Apps, psetRepair{App: h.App, Status: psetToChange, Detail: h.Detail, name: h.App})
		}
	}
	if len(res.Apps) > 0 && !dryRun {
		psetPrintRepair(stderr, res)
		q := fmt.Sprintf("Register the git webhook of %d app(s) in project %q", len(res.Apps), res.Project.Name)
		if err := confirmAction(os.Stdin, stderr, q, yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		stopped := false
		for i := range res.Apps {
			if stopped {
				res.Apps[i].Status, res.Apps[i].Detail = psetNotTried, ""
				continue
			}
			stopped = psetRepairOne(ctx, c, &res.Apps[i])
		}
	}
	if rc := writeScheduledTaskResult(stdout, stderr, of, res, func() { psetPrintRepair(stdout, res) }); rc != exitOK {
		return rc
	}
	// An app that could not be read may still need the repair.
	if len(res.Notes) > 0 || slices.ContainsFunc(res.Apps, func(a psetRepair) bool {
		return a.Status != psetRepaired && a.Status != psetHealthy && a.Status != psetToChange
	}) {
		return exitAPIError
	}
	return exitOK
}

func psetCompareTime(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
