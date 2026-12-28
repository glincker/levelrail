package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/brand"
)

const developerStartMaxApps = 8

type developerStartApp struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

type developerStartStep struct {
	ID      string `json:"id"`
	Done    bool   `json:"done"`
	Command string `json:"command,omitempty"`
}

type developerStartResponse struct {
	Steps     []developerStartStep `json:"steps"`
	Apps      []developerStartApp  `json:"apps"`
	AppsTotal int                  `json:"apps_total"`
	NextStep  string               `json:"next_step,omitempty"`
}

// handleGetDeveloperStart returns the developer first steps and progress.
// handleGetDeveloperStart handles GET /api/v1/me/developer-start. Progress is derived from what
// the caller has actually done, so it is remembered without storing anything.
func (rt *Router) handleGetDeveloperStart(w http.ResponseWriter, r *http.Request) {
	// ref: 7a1ec5e96a16
	userID, _, ok := rt.accountCaller(w, r, AbilityRead)
	if !ok {
		return
	}
	ctx := r.Context()
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: developer start: app visibility", err)
		return
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.internalError(w, "api: developer start: list apps", err)
		return
	}
	copies, previewed, err := rt.developerPreviews(ctx, canRead)
	if err != nil {
		rt.internalError(w, "api: developer start: list previews", err)
		return
	}
	var names []string
	for _, s := range svcs {
		if canRead(s.Name) && !copies[s.Name] {
			names = append(names, s.Name)
		}
	}
	slices.Sort(names)
	out := developerStartResponse{Apps: []developerStartApp{}, AppsTotal: len(names)}
	for _, n := range names[:min(len(names), developerStartMaxApps)] {
		out.Apps = append(out.Apps, developerStartApp{Name: n, URL: rt.AppPublicURL(ctx, n)})
	}

	tokens, err := rt.tokens.ListAPITokens(ctx)
	if err != nil {
		rt.internalError(w, "api: developer start: list tokens", err)
		return
	}
	var cliUsed, agentUsed bool
	for _, t := range tokens {
		if t.OwnerUserID != userID || t.RevokedAt != nil || t.LastUsedAt == nil {
			continue
		}
		if t.AgentName == "" {
			cliUsed = true
		} else {
			agentUsed = true
		}
	}

	cli := brand.DefaultClientCommand()
	server := strings.TrimRight(rt.developerStartServerURL(r), "/")
	preview := cli + " deploy --preview"
	if len(out.Apps) > 0 {
		preview = fmt.Sprintf("%s deploy --app %s --preview", cli, out.Apps[0].Name)
	}
	out.Steps = []developerStartStep{
		{ID: "cli", Done: cliUsed, Command: fmt.Sprintf("%s login --device --api-url %s", cli, server)},
		{ID: "apps", Done: len(names) > 0, Command: cli + " apps list"},
		{ID: "preview", Done: previewed, Command: preview},
		{ID: "agent", Done: agentUsed, Command: cli + " mcp add claude-code"},
	}
	for _, s := range out.Steps {
		if !s.Done {
			out.NextStep = s.ID
			break
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// developerPreviews returns the services that are preview copies and whether any visible app has one.
func (rt *Router) developerPreviews(ctx context.Context, canRead func(string) bool) (copies map[string]bool, previewed bool, err error) {
	copies = map[string]bool{}
	prs, err := rt.previewEnvironments.ListPreviewEnvironments(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("list preview environments: %w", err)
	}
	for _, p := range prs {
		copies[p.PreviewAppID] = true
		previewed = previewed || canRead(p.AppName)
	}
	branches, err := rt.branchDeploys.ListBranchDeploys(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("list branch deploys: %w", err)
	}
	for _, b := range branches {
		copies[b.DeployAppID] = true
		previewed = previewed || canRead(b.AppName)
	}
	return copies, previewed, nil
}

// developerStartServerURL is the address a teammate's CLI should log in to.
func (rt *Router) developerStartServerURL(r *http.Request) string {
	if u, err := rt.ingressSettings.GetDashboardURL(r.Context()); err == nil && u != "" {
		return u
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
