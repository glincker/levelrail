package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	quickstartPrefKey    = "quickstart"
	quickstartPrefMax    = 1024
	quickstartConnect    = "connect_source"
	quickstartFirstApp   = "first_deploy"
	quickstartOpenApp    = "open_app"
	quickstartConnectHub = "connect_hub"
)

// quickstartStepIDs is the fixed order; the last one is optional.
var quickstartStepIDs = []string{quickstartConnect, quickstartFirstApp, quickstartOpenApp, quickstartConnectHub}

type quickstartStep struct {
	ID       string `json:"id"`
	Done     bool   `json:"done"`
	Skipped  bool   `json:"skipped"`
	Href     string `json:"href"`
	Optional bool   `json:"optional"`
}

type quickstartSample struct {
	TemplateID string `json:"template_id"`
}

// meQuickstartResource is the caller's quickstart list, derived from live state on every read.
type meQuickstartResource struct {
	Steps              []quickstartStep  `json:"steps"`
	Done               int               `json:"done"`
	Total              int               `json:"total"`
	NextStep           *string           `json:"next_step"`
	Dismissed          bool              `json:"dismissed"`
	FirstDeploySeconds *int64            `json:"first_deploy_seconds"`
	Sample             *quickstartSample `json:"sample"`
}

type meQuickstartRequest struct {
	Step string `json:"step"`
}

// quickstartPrefs is the stored per-user part: choices only, never progress.
type quickstartPrefs struct {
	Skipped   []string `json:"skipped"`
	Dismissed bool     `json:"dismissed"`
}

type quickstartDeployTimes interface {
	SucceededDeployTimes(ctx context.Context) (map[string]time.Time, error)
}

// quickstartOwner resolves the caller's user id; ownerless tokens and pinned links have none.
func (rt *Router) quickstartOwner(r *http.Request) string {
	// ref: 4af028c100a5
	if _, pinned := rt.currentPinnedSession(r); pinned {
		return ""
	}
	if id, ok := rt.currentSessionUserID(r); ok {
		return id
	}
	if rec, ok := r.Context().Value(tokenIdentityKey{}).(*store.APIToken); ok {
		return rec.OwnerUserID
	}
	return ""
}

func (rt *Router) loadQuickstartPrefs(ctx context.Context, userID string) (quickstartPrefs, error) {
	p := quickstartPrefs{Skipped: []string{}}
	db := rt.userPreferencesDB()
	if db == nil || userID == "" {
		return p, nil
	}
	raw, found, err := db.GetUserPreference(ctx, userID, quickstartPrefKey)
	if err != nil || !found {
		return p, err
	}
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return quickstartPrefs{Skipped: []string{}}, nil
	}
	if p.Skipped == nil {
		p.Skipped = []string{}
	}
	return p, nil
}

func (rt *Router) saveQuickstartPrefs(ctx context.Context, userID string, p quickstartPrefs) error {
	db := rt.userPreferencesDB()
	if db == nil {
		return errors.New("preferences store unavailable")
	}
	sort.Strings(p.Skipped)
	p.Skipped = slices.Compact(p.Skipped)
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return db.SetUserPreference(ctx, userID, quickstartPrefKey, string(raw), quickstartPrefMax)
}

// quickstartFacts is what the server can see for the caller, gathered with bounded queries.
type quickstartFacts struct {
	gitConnected bool
	anyApp       bool
	deployed     bool
	openApp      string
	hubConnected bool
	firstDeploy  *time.Time
}

func (rt *Router) collectQuickstartFacts(r *http.Request) (quickstartFacts, error) {
	ctx := r.Context()
	var f quickstartFacts
	fs, ok := rt.apps.(appFilterStore)
	if !ok {
		return f, errNoFilteredList
	}
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		return f, err
	}
	names, err := fs.ListAppNamesFiltered(ctx, store.AppListFilter{})
	if err != nil {
		return f, err
	}
	visible := make(map[string]bool, len(names))
	for _, n := range names {
		if canRead(n) {
			visible[n] = true
		}
	}
	f.anyApp = len(visible) > 0
	f.gitConnected = rt.quickstartGitConnected(ctx)
	f.hubConnected = rt.quickstartHubConnected(r)
	if !f.anyApp {
		return f, nil
	}
	if dt, ok := rt.deploys.(quickstartDeployTimes); ok {
		times, err := dt.SucceededDeployTimes(ctx)
		if err != nil {
			return f, err
		}
		for n, t := range times {
			if !visible[n] {
				continue
			}
			f.deployed = true
			if f.firstDeploy == nil || t.Before(*f.firstDeploy) {
				t := t
				f.firstDeploy = &t
			}
		}
		if f.deployed {
			f.openApp = rt.quickstartReachableApp(ctx, visible, times)
		}
	}
	return f, nil
}

// quickstartReachableApp picks the first deployed visible app (by name) that has a domain.
func (rt *Router) quickstartReachableApp(ctx context.Context, visible map[string]bool, deployed map[string]time.Time) string {
	rows, err := rt.domains.ListServiceDomains(ctx)
	if err != nil {
		rt.logger.Warn("api: quickstart: list domains failed", slog.String("error", err.Error()))
		return ""
	}
	best := ""
	for _, d := range rows {
		if _, ok := deployed[d.ServiceName]; !ok || !visible[d.ServiceName] {
			continue
		}
		if best == "" || d.ServiceName < best {
			best = d.ServiceName
		}
	}
	return best
}

func (rt *Router) quickstartGitConnected(ctx context.Context) bool {
	statuses := []gitProviderResource{rt.withDeviceAccounts(ctx, rt.githubProviderStatus(ctx))}
	for _, p := range connectionGitProviders {
		statuses = append(statuses, rt.gitProviderStatusFor(ctx, p))
	}
	for _, p := range statuses {
		if p.Connected {
			return true
		}
	}
	return false
}

// quickstartHubConnected reads the same registry as GET /api/v1/hubs, without the root-only counters.
func (rt *Router) quickstartHubConnected(r *http.Request) bool {
	for _, p := range rt.hubRegistry().List() {
		if p.Status(r.Context(), false).Connected {
			return true
		}
	}
	return false
}

func (rt *Router) buildQuickstart(r *http.Request, userID string, p quickstartPrefs) (meQuickstartResource, error) {
	f, err := rt.collectQuickstartFacts(r)
	if err != nil {
		return meQuickstartResource{}, err
	}
	canAct := false
	if _, _, abilities, perr := rt.callerPrincipal(r); perr == nil {
		canAct = hasAbility(abilities, AbilityWrite)
	}
	out := meQuickstartResource{Steps: make([]quickstartStep, 0, len(quickstartStepIDs)), Dismissed: p.Dismissed}
	for _, id := range quickstartStepIDs {
		s := quickstartStep{ID: id, Skipped: slices.Contains(p.Skipped, id), Optional: id == quickstartConnectHub}
		switch id {
		case quickstartConnect:
			s.Done, s.Href = f.gitConnected || f.anyApp, "/settings/git-connections"
		case quickstartFirstApp:
			s.Done, s.Href = f.deployed, "/apps/new"
		case quickstartOpenApp:
			s.Done, s.Href = f.openApp != "", "/apps"
			if f.openApp != "" {
				s.Href = "/apps/" + f.openApp
			}
		case quickstartConnectHub:
			s.Done, s.Href = f.hubConnected, "/hubs"
		}
		if !canAct {
			s.Done, s.Href = false, ""
		}
		out.Steps = append(out.Steps, s)
		if s.Optional {
			continue
		}
		out.Total++
		if s.Done || s.Skipped {
			out.Done++
		} else if out.NextStep == nil {
			next := id
			out.NextStep = &next
		}
	}
	if f.firstDeploy != nil && userID != "" {
		if u, err := rt.auth.GetUserByID(r.Context(), userID); err == nil && !u.CreatedAt.IsZero() {
			secs := int64(f.firstDeploy.Sub(u.CreatedAt).Seconds())
			if secs < 0 {
				secs = 0
			}
			out.FirstDeploySeconds = &secs
		}
	}
	if rt.runtimeSettings != nil {
		if id := rt.runtimeSettings.String(r.Context(), runtimesettings.KeyOnboardingQuickstartSampleTemplate); id != "" {
			out.Sample = &quickstartSample{TemplateID: id}
		}
	}
	return out, nil
}

func (rt *Router) writeQuickstart(w http.ResponseWriter, r *http.Request, userID string, p quickstartPrefs) {
	body, err := rt.buildQuickstart(r, userID, p)
	if err != nil {
		rt.internalError(w, "api: build quickstart failed", err)
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// handleGetMeQuickstart returns the caller's first-deploy checklist, derived from live state.
func (rt *Router) handleGetMeQuickstart(w http.ResponseWriter, r *http.Request) {
	userID := rt.quickstartOwner(r)
	p, err := rt.loadQuickstartPrefs(r.Context(), userID)
	if err != nil {
		rt.internalError(w, "api: load quickstart choices failed", err)
		return
	}
	rt.writeQuickstart(w, r, userID, p)
}

// quickstartWriter resolves the owner for a write; ownerless callers get 403.
func (rt *Router) quickstartWriter(w http.ResponseWriter, r *http.Request) (string, quickstartPrefs, bool) {
	userID := rt.quickstartOwner(r)
	if userID == "" {
		writeError(w, http.StatusForbidden, "this caller is not tied to a user account")
		return "", quickstartPrefs{}, false
	}
	p, err := rt.loadQuickstartPrefs(r.Context(), userID)
	if err != nil {
		rt.internalError(w, "api: load quickstart choices failed", err)
		return "", quickstartPrefs{}, false
	}
	return userID, p, true
}

func (rt *Router) quickstartStepChange(skip bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, p, ok := rt.quickstartWriter(w, r)
		if !ok {
			return
		}
		var req meQuickstartRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		if !slices.Contains(quickstartStepIDs, req.Step) {
			writeError(w, http.StatusBadRequest, "unknown_step")
			return
		}
		if skip {
			p.Skipped = append(p.Skipped, req.Step)
		} else {
			p.Skipped = slices.DeleteFunc(p.Skipped, func(s string) bool { return s == req.Step })
		}
		rt.saveAndWriteQuickstart(w, r, userID, p)
	}
}

func (rt *Router) saveAndWriteQuickstart(w http.ResponseWriter, r *http.Request, userID string, p quickstartPrefs) {
	if err := rt.saveQuickstartPrefs(r.Context(), userID, p); err != nil {
		rt.internalError(w, "api: save quickstart choices failed", err)
		return
	}
	rt.writeQuickstart(w, r, userID, p)
}

// handleSkipMeQuickstart hides one step for the caller.
func (rt *Router) handleSkipMeQuickstart(w http.ResponseWriter, r *http.Request) {
	rt.quickstartStepChange(true)(w, r)
}

// handleUnskipMeQuickstart brings a skipped step back.
func (rt *Router) handleUnskipMeQuickstart(w http.ResponseWriter, r *http.Request) {
	rt.quickstartStepChange(false)(w, r)
}

// handleDismissMeQuickstart hides the quickstart for the caller.
func (rt *Router) handleDismissMeQuickstart(w http.ResponseWriter, r *http.Request) {
	userID, p, ok := rt.quickstartWriter(w, r)
	if !ok {
		return
	}
	p.Dismissed = true
	rt.saveAndWriteQuickstart(w, r, userID, p)
}

// handleResetMeQuickstart clears the caller's skips and dismissal.
func (rt *Router) handleResetMeQuickstart(w http.ResponseWriter, r *http.Request) {
	userID, _, ok := rt.quickstartWriter(w, r)
	if !ok {
		return
	}
	if db := rt.userPreferencesDB(); db != nil {
		if err := db.DeleteUserPreference(r.Context(), userID, quickstartPrefKey); err != nil {
			rt.internalError(w, "api: reset quickstart choices failed", err)
			return
		}
	}
	rt.writeQuickstart(w, r, userID, quickstartPrefs{Skipped: []string{}})
}
