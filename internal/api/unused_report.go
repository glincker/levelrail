package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretconn"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/unused"
)

// unusedReportSecretLimit bounds the orphaned app secret rows read per report.
const unusedReportSecretLimit = 1000

// unusedReportResponse is read only: names and times, never a secret value.
type unusedReportResponse struct {
	IdleDays int              `json:"idle_days"`
	Apps     []unused.IdleApp `json:"apps"`
	Secrets  []unused.Secret  `json:"secrets"`
	Routes   []unused.Route   `json:"routes"`
	// Databases have no known use; DatabasesKept says why the others stay. Total leaves both out,
	// because the dashboard uses it to decide whether the app, secret and route list is empty.
	Databases     []unused.Database     `json:"databases"`
	DatabasesKept []unused.KeptDatabase `json:"databases_kept"`
	DatabasesNote string                `json:"databases_note,omitempty"`
	Total         int                   `json:"total"`
	Note          string                `json:"note"`
}

// handleUnusedReport handles GET /api/v1/unused-report. It lists what a cleanup
// could remove and deletes nothing. Instance wide items (connections, orphaned
// secrets, redirects) show only to a caller with no project or app restriction.
func (rt *Router) handleUnusedReport(w http.ResponseWriter, r *http.Request) {
	// ref: 85ad3e44fa74
	ctx := r.Context()
	canRead, filtered, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: unused report: resolve caller failed", err)
		return
	}
	all, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.internalError(w, "api: unused report: list apps failed", err)
		return
	}
	apps := rt.unusedApps(ctx, all)
	days := rt.unusedIdleDays(ctx)
	visible := make([]unused.App, 0, len(apps))
	for _, a := range apps {
		if canRead(a.Name) {
			visible = append(visible, a)
		}
	}
	out := unusedReportResponse{
		IdleDays: days,
		Apps:     unused.IdleApps(visible, days, time.Now()),
		Secrets:  []unused.Secret{},
		Routes:   unused.DeadRoutes(stoppedOnly(visible), nil),
		Note:     "This report only lists items. Nothing is deleted.",

		Databases: []unused.Database{}, DatabasesKept: []unused.KeptDatabase{}, DatabasesNote: unusedDatabasesHidden,
	}
	if !filtered {
		out.Secrets, out.Routes, err = rt.unusedInstanceItems(ctx, apps)
		if err != nil {
			rt.internalError(w, "api: unused report: instance items failed", err)
			return
		}
		out.DatabasesNote = ""
		if out.Databases, out.DatabasesKept, err = rt.unusedDatabases(ctx, all); err != nil {
			rt.logger.Warn("api: unused report: databases failed", slog.String("error", err.Error()))
			out.Databases, out.DatabasesKept, out.DatabasesNote = []unused.Database{}, []unused.KeptDatabase{}, "The databases could not be checked, see the server log."
		}
	}
	out.Total = len(out.Apps) + len(out.Secrets) + len(out.Routes)
	writeJSON(w, http.StatusOK, out)
}

func stoppedOnly(apps []unused.App) []unused.App {
	out := apps[:0:0]
	for _, a := range apps {
		if a.Stopped {
			out = append(out, a)
		}
	}
	return out
}

func (rt *Router) unusedIdleDays(ctx context.Context) int {
	svc := rt.runtimeSettings
	if svc == nil {
		svc = runtimesettings.New(nil, func(string) (string, bool) { return "", false })
	}
	return svc.Int(ctx, runtimesettings.KeyUnusedIdleDays)
}

// unusedApps maps services to the report shape; a failed side lookup only
// leaves that app out of the idle list, it never fails the report.
func (rt *Router) unusedApps(ctx context.Context, svcs []store.DesiredService) []unused.App {
	var last map[string]time.Time
	if src, ok := rt.apps.(latestDeployActivitySource); ok {
		last, _ = src.LatestDeployActivity(ctx)
	}
	sleeping := map[string]time.Time{}
	if rows, err := rt.appSleep.ListAppSleep(ctx); err == nil {
		for _, s := range rows {
			if s.Sleeping {
				sleeping[s.ServiceName] = s.Since
			}
		}
	}
	out := make([]unused.App, 0, len(svcs))
	for _, s := range svcs {
		a := unused.App{Name: s.Name, Domains: s.Domains, LastActive: last[s.Name]}
		since, asleep := sleeping[s.Name]
		a.Stopped = s.Replicas == 0 || s.Suspended || asleep
		if asleep && since.After(a.LastActive) {
			a.LastActive = since
		}
		if a.Stopped && !asleep {
			if at := rt.lastStopEvent(ctx, s.Name); at.After(a.LastActive) {
				a.LastActive = at
			}
		}
		seen := map[string]bool{}
		add := func(conn string) {
			if conn != "" && !seen[conn] {
				seen[conn] = true
				a.SecretConns = append(a.SecretConns, conn)
			}
		}
		for _, v := range s.VaultEnv {
			// A legacy reference has no connection name; it uses the implicit vault connection.
			conn := v.Conn
			if conn == "" {
				conn = secretconn.LegacyVaultName
			}
			add(conn)
		}
		for _, v := range s.Env {
			add(unused.ConnFromEnv(v))
		}
		out = append(out, a)
	}
	return out
}

// lastStopEvent is when an operator stop or a scale (to zero) was last recorded; it dates
// idleness better than the last deploy. Zero when no event store or no event.
func (rt *Router) lastStopEvent(ctx context.Context, name string) time.Time {
	events := rt.appEvents()
	if events == nil {
		return time.Time{}
	}
	list, err := events.ListAppEvents(ctx, name, nil, time.Time{}, []string{store.AppEventSuspend, store.AppEventScale}, 1)
	if err != nil || len(list) == 0 {
		return time.Time{}
	}
	return list[0].CreatedAt
}

func (rt *Router) unusedInstanceItems(ctx context.Context, apps []unused.App) ([]unused.Secret, []unused.Route, error) {
	var conns []string
	if rt.secretConns != nil {
		list, err := rt.secretConns.List(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, c := range list {
			conns = append(conns, c.Name)
		}
	}
	// Databases and static sites keep values under their own name, so they are live owners too.
	// A failed listing fails the report: unknown ownership must never read as deleted.
	live := map[string]bool{}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list databases: %w", err)
	}
	for _, d := range dbs {
		live[d.Name] = true
	}
	var sites []store.StaticSite
	if rt.staticSites != nil {
		if sites, err = rt.staticSites.ListStaticSites(ctx); err != nil {
			return nil, nil, fmt.Errorf("list static sites: %w", err)
		}
		for _, site := range sites {
			live[site.Name] = true
		}
	}
	var owned []unused.OwnedSecret
	if lister, ok := rt.staleSecretCounter.(staleSecretLister); ok {
		rows, err := lister.ListStaleSecrets(ctx, time.Now().UTC().Add(time.Minute), unusedReportSecretLimit)
		if err != nil {
			return nil, nil, err
		}
		for _, s := range rows {
			// A colon scoped owner is a control plane namespace, never an app name.
			if s.Scope == "app" && !live[s.Owner] && !strings.Contains(s.Owner, ":") && !spec.IsInternalSecretOwner(s.Owner) {
				owned = append(owned, unused.OwnedSecret{Owner: s.Owner, Key: s.Key})
			}
		}
	}
	var redirects []string
	if rt.domainRedirect != nil {
		rows, err := rt.domainRedirect.ListDomainRedirects(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, d := range rows {
			redirects = append(redirects, d.Domain)
		}
	}
	// Running apps and static sites still serve their domains, so only a redirect nobody serves is dead.
	serving := slices.Clone(apps)
	for _, site := range sites {
		serving = append(serving, unused.App{Name: site.Name, Domains: site.Domains})
	}
	return unused.FindSecrets(conns, owned, apps), unused.DeadRoutes(serving, redirects), nil
}
