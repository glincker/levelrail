package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/quota"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envQuotaDefaultApps      = "APP_QUOTA_DEFAULT_MAX_APPS"
	envQuotaDefaultDatabases = "APP_QUOTA_DEFAULT_MAX_DATABASES"
	envQuotaDefaultMemoryMB  = "APP_QUOTA_DEFAULT_MAX_MEMORY_MB"
	envQuotaDefaultCPU       = "APP_QUOTA_DEFAULT_MAX_CPU"
	envQuotaDefaultPreviews  = "APP_QUOTA_DEFAULT_MAX_PREVIEWS"
	envQuotaWarnPercent      = "APP_QUOTA_WARN_PERCENT"

	defaultQuotaWarnPercent = 80
	quotaExceededCode       = "quota_exceeded"
	bytesPerMB              = 1 << 20
	nanoCPUsPerCore         = 1_000_000_000
)

// quotaStore is what quota enforcement and its handlers need; *store.DB
// satisfies it.
type quotaStore interface {
	GetQuota(ctx context.Context, scope, scopeID string) (quota.Amounts, error)
	SetQuota(ctx context.Context, scope, scopeID string, a quota.Amounts) error
	DeleteQuota(ctx context.Context, scope, scopeID string) error
	QuotaUsage(ctx context.Context, scope, scopeID string) (quota.Amounts, error)
	QuotaScopeIDs(ctx context.Context, scope string) ([]string, error)
	TeamOfProject(ctx context.Context, projectID string) (string, error)
	OwnerOfApp(ctx context.Context, name string) (*store.ResourceOwner, error)
	OwnerOfDatabase(ctx context.Context, name string) (*store.ResourceOwner, error)
}

func (rt *Router) quotaDB() quotaStore {
	for _, candidate := range []any{rt.apps, rt.projects, rt.policies} {
		if s, ok := candidate.(quotaStore); ok {
			return s
		}
	}
	return nil
}

// quotaDefaults reads the instance wide limits applied wherever a team or
// project has none of its own, live from runtime settings (env only seeds
// them). All zero means unlimited.
func (rt *Router) quotaDefaults(ctx context.Context) quota.Amounts {
	get := func(key, env string) string {
		if rt.runtimeSettings != nil {
			return rt.runtimeSettings.String(ctx, key)
		}
		return os.Getenv(env)
	}
	num := func(key, env string) int64 {
		n, err := strconv.ParseInt(strings.TrimSpace(get(key, env)), 10, 64)
		if err != nil || n < 0 {
			return 0
		}
		return n
	}
	cpu, err := strconv.ParseFloat(strings.TrimSpace(get(runtimesettings.KeyQuotaDefaultMaxCPU, envQuotaDefaultCPU)), 64)
	if err != nil || cpu < 0 || math.IsNaN(cpu) || math.IsInf(cpu, 0) {
		cpu = 0
	}
	return quota.Amounts{
		Apps:        num(runtimesettings.KeyQuotaDefaultMaxApps, envQuotaDefaultApps),
		Databases:   num(runtimesettings.KeyQuotaDefaultMaxDatabases, envQuotaDefaultDatabases),
		MemoryBytes: num(runtimesettings.KeyQuotaDefaultMaxMemoryMB, envQuotaDefaultMemoryMB) * bytesPerMB,
		NanoCPUs:    int64(cpu * nanoCPUsPerCore),
		Previews:    num(runtimesettings.KeyQuotaDefaultMaxPreviews, envQuotaDefaultPreviews),
	}
}

func quotaWarnPercent() int {
	if n, err := strconv.Atoi(os.Getenv(envQuotaWarnPercent)); err == nil && n > 0 && n <= 100 {
		return n
	}
	return defaultQuotaWarnPercent
}

// effectiveQuota returns a scope's limits with the instance defaults filled in.
func (rt *Router) effectiveQuota(ctx context.Context, db quotaStore, scope, scopeID string) (quota.Amounts, error) {
	explicit, err := db.GetQuota(ctx, scope, scopeID)
	if err != nil {
		return quota.Amounts{}, err
	}
	return quota.Merge(explicit, rt.quotaDefaults(ctx)), nil
}

// serviceReservation is what one service holds: memory and CPU per replica.
func serviceReservation(res *store.ServiceResources, replicas int) quota.Amounts {
	if res == nil {
		return quota.Amounts{}
	}
	n := int64(max(replicas, 1))
	// /dev/shm is charged to the memory cgroup, so mem_limit bounds it when set.
	mem, nano := res.QuotaCharge()
	if mem == 0 {
		mem = res.ShmSizeBytes
	}
	return quota.Amounts{MemoryBytes: mem * n, NanoCPUs: nano * n}
}

// quotaDenial is a refused change, naming the scope, limit and usage.
type quotaDenial struct {
	scope     string
	scopeName string
	v         quota.Violation
}

func (d quotaDenial) message() string {
	return fmt.Sprintf("%s %q has reached its %s quota: %s of %s used, %s more requested",
		d.scope, d.scopeName, d.v.Resource,
		formatQuotaAmount(d.v.Resource, d.v.Used), formatQuotaAmount(d.v.Resource, d.v.Limit),
		formatQuotaAmount(d.v.Resource, d.v.Requested))
}

func formatQuotaAmount(resource string, n int64) string {
	switch resource {
	case quota.ResourceMemory:
		return fmt.Sprintf("%d MB", n/bytesPerMB)
	case quota.ResourceCPU:
		return strconv.FormatFloat(float64(n)/nanoCPUsPerCore, 'f', -1, 64) + " CPU"
	}
	return strconv.FormatInt(n, 10)
}

func writeQuotaDenied(w http.ResponseWriter, d quotaDenial) {
	writeCodedError(w, http.StatusConflict, quotaExceededCode, d.message())
}

// scopeName is a project or team's display name, falling back to its id.
func (rt *Router) quotaScopeName(ctx context.Context, scope, id string) string {
	if scope == quota.ScopeProject && rt.projects != nil {
		if p, err := rt.projects.GetProject(ctx, id); err == nil && p.Name != "" {
			return p.Name
		}
	}
	if scope == quota.ScopeEnvironment && rt.environments != nil {
		if e, err := rt.environments.GetEnvironment(ctx, id); err == nil && e.Name != "" {
			return e.Name
		}
	}
	if scope == quota.ScopeTeam {
		if o, ok := rt.projects.(interface {
			GetOrganization(context.Context, string) (store.Organization, error)
		}); ok {
			if org, err := o.GetOrganization(ctx, id); err == nil && org.Name != "" {
				return org.Name
			}
		}
	}
	return id
}

// quotaDenialFor checks delta against the destination environment, project
// and team, skipping any scope the resource already sits in (from). Every
// scope must pass, so the lowest ceiling wins. envID may be empty. Callers
// that race must hold quotaMu, or be serialized some other way.
func (rt *Router) quotaDenialFor(ctx context.Context, db quotaStore, projectID, envID string, from store.ResourceOwner, delta quota.Amounts) (*quotaDenial, error) {
	teamID := store.DefaultTeamID
	if projectID != "" {
		t, err := db.TeamOfProject(ctx, projectID)
		if err != nil {
			return nil, err
		}
		teamID = t
	}
	type target struct{ scope, id string }
	var targets []target
	if projectID != "" && projectID != from.ProjectID {
		targets = append(targets, target{quota.ScopeProject, projectID})
	}
	if teamID != from.TeamID {
		targets = append(targets, target{quota.ScopeTeam, teamID})
	}
	if envID != "" {
		targets = append(targets, target{quota.ScopeEnvironment, envID})
	}
	for _, t := range targets {
		limits, err := rt.effectiveQuota(ctx, db, t.scope, t.id)
		if err != nil {
			return nil, err
		}
		if limits.Unlimited() {
			continue
		}
		used, err := db.QuotaUsage(ctx, t.scope, t.id)
		if err != nil {
			return nil, err
		}
		jobs, err := imageJobQuotaUsage(ctx, db, t.scope, t.id)
		if err != nil {
			return nil, err
		}
		used.MemoryBytes, used.NanoCPUs = used.MemoryBytes+jobs.MemoryBytes, used.NanoCPUs+jobs.NanoCPUs
		if vs := quota.Check(limits, used, delta); len(vs) > 0 {
			return &quotaDenial{scope: t.scope, scopeName: rt.quotaScopeName(ctx, t.scope, t.id), v: vs[0]}, nil
		}
	}
	return nil, nil
}

// admitQuota is the atomic check for one create or change. On success the
// returned release must be called after the change is saved, so concurrent
// creates cannot both pass the same remaining headroom.
func (rt *Router) admitQuota(ctx context.Context, projectID string, from store.ResourceOwner, delta quota.Amounts) (release func(), denial *quotaDenial, err error) {
	return rt.admitQuotaEnv(ctx, projectID, "", from, delta)
}

// admitQuotaEnv is admitQuota that also checks the environment's own ceiling.
func (rt *Router) admitQuotaEnv(ctx context.Context, projectID, envID string, from store.ResourceOwner, delta quota.Amounts) (release func(), denial *quotaDenial, err error) {
	noop := func() {}
	db := rt.quotaDB()
	if db == nil {
		return noop, nil, nil
	}
	rt.quotaMu.Lock()
	denial, err = rt.quotaDenialFor(ctx, db, projectID, envID, from, delta)
	if err != nil || denial != nil {
		rt.quotaMu.Unlock()
		return noop, denial, err
	}
	return rt.quotaMu.Unlock, nil, nil
}

// admitQuotaOrWrite runs admitQuota and writes the 409 or 500 itself.
func (rt *Router) admitQuotaOrWrite(w http.ResponseWriter, r *http.Request, projectID string, from store.ResourceOwner, delta quota.Amounts) (func(), bool) {
	return rt.admitQuotaEnvOrWrite(w, r, projectID, "", from, delta)
}

// admitQuotaEnvOrWrite is admitQuotaOrWrite with the environment ceiling.
func (rt *Router) admitQuotaEnvOrWrite(w http.ResponseWriter, r *http.Request, projectID, envID string, from store.ResourceOwner, delta quota.Amounts) (func(), bool) {
	release, denial, err := rt.admitQuotaEnv(r.Context(), projectID, envID, from, delta)
	if err != nil {
		rt.internalError(w, "api: quota check failed", err, slog.String("project_id", projectID))
		return nil, false
	}
	if denial != nil {
		writeQuotaDenied(w, *denial)
		return nil, false
	}
	return release, true
}

// previewQuotaReason refuses a new preview that would exceed the owning
// project or team quota. The preview admit mutex already serializes callers.
func (rt *Router) previewQuotaReason(ctx context.Context, appName string) (string, error) {
	db := rt.quotaDB()
	if db == nil {
		return "", nil
	}
	owner, err := db.OwnerOfApp(ctx, appName)
	if err != nil || owner == nil {
		return "", err
	}
	denial, err := rt.quotaDenialFor(ctx, db, owner.ProjectID, "", store.ResourceOwner{}, quota.Amounts{Previews: 1})
	if err != nil || denial == nil {
		return "", err
	}
	return "Quota exceeded: " + denial.message() + ".", nil
}

type quotaLimitsResource struct {
	MaxApps      int64   `json:"max_apps"`
	MaxDatabases int64   `json:"max_databases"`
	MaxMemoryMB  int64   `json:"max_memory_mb"`
	MaxCPU       float64 `json:"max_cpu"`
	MaxPreviews  int64   `json:"max_previews"`
}

type quotaUsageResource struct {
	Apps      int64   `json:"apps"`
	Databases int64   `json:"databases"`
	MemoryMB  int64   `json:"memory_mb"`
	CPU       float64 `json:"cpu"`
	Previews  int64   `json:"previews"`
}

type quotaResource struct {
	Scope     string              `json:"scope"`
	ScopeID   string              `json:"scope_id"`
	Name      string              `json:"name"`
	Limits    quotaLimitsResource `json:"limits"`
	Effective quotaLimitsResource `json:"effective_limits"`
	Usage     quotaUsageResource  `json:"usage"`
	// Live is omitted when no metrics are available for the scope.
	Live        *quotaLiveResource `json:"live_usage,omitempty"`
	WarnPercent int                `json:"warn_percent"`
	CanManage   bool               `json:"can_manage"`
	// Headroom is what still fits under the effective limits, per dimension.
	Headroom []quotaHeadroomResource `json:"headroom"`
}

type quotaHeadroomResource struct {
	Resource  string `json:"resource"`
	Left      int64  `json:"left"`
	Unlimited bool   `json:"unlimited"`
}

func headroomResource(limits, used quota.Amounts) []quotaHeadroomResource {
	rows := quota.Headroom(limits, used)
	out := make([]quotaHeadroomResource, len(rows))
	for i, r := range rows {
		out[i] = quotaHeadroomResource{Resource: r.Resource, Left: r.Left, Unlimited: r.Unlimited}
	}
	return out
}

func limitsResource(a quota.Amounts) quotaLimitsResource {
	return quotaLimitsResource{
		MaxApps: a.Apps, MaxDatabases: a.Databases, MaxMemoryMB: a.MemoryBytes / bytesPerMB,
		MaxCPU: float64(a.NanoCPUs) / nanoCPUsPerCore, MaxPreviews: a.Previews,
	}
}

func (l quotaLimitsResource) amounts() (quota.Amounts, error) {
	if l.MaxApps < 0 || l.MaxDatabases < 0 || l.MaxMemoryMB < 0 || l.MaxCPU < 0 || l.MaxPreviews < 0 ||
		math.IsNaN(l.MaxCPU) || math.IsInf(l.MaxCPU, 0) {
		return quota.Amounts{}, errors.New("quota limits cannot be negative; use 0 for unlimited")
	}
	return quota.Amounts{
		Apps: l.MaxApps, Databases: l.MaxDatabases, MemoryBytes: l.MaxMemoryMB * bytesPerMB,
		NanoCPUs: int64(math.Round(l.MaxCPU * nanoCPUsPerCore)), Previews: l.MaxPreviews,
	}, nil
}

func usageResource(a quota.Amounts) quotaUsageResource {
	return quotaUsageResource{
		Apps: a.Apps, Databases: a.Databases, MemoryMB: a.MemoryBytes / bytesPerMB,
		CPU: float64(a.NanoCPUs) / nanoCPUsPerCore, Previews: a.Previews,
	}
}

// quotaTarget resolves {id} to the owning team and the scope being edited.
func (rt *Router) quotaTarget(w http.ResponseWriter, r *http.Request, scope string) (db quotaStore, scopeID, teamID string, ok bool) {
	db = rt.quotaDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "quotas are not available on this control plane")
		return nil, "", "", false
	}
	scopeID, teamID = r.PathValue("id"), r.PathValue("id")
	if scope == quota.ScopeEnvironment {
		o, ok := db.(interface {
			TeamOfEnvironment(context.Context, string) (store.ResourceOwner, error)
		})
		if !ok {
			writeError(w, http.StatusNotImplemented, "environment quotas are not available on this control plane")
			return nil, "", "", false
		}
		owner, err := o.TeamOfEnvironment(r.Context(), scopeID)
		if errors.Is(err, store.ErrEnvironmentNotFound) {
			writeError(w, http.StatusNotFound, "environment not found")
			return nil, "", "", false
		}
		if err != nil {
			rt.internalError(w, "api: quota: team of environment", err)
			return nil, "", "", false
		}
		return db, scopeID, owner.TeamID, true
	}
	if scope == quota.ScopeProject {
		t, err := db.TeamOfProject(r.Context(), scopeID)
		if errors.Is(err, store.ErrProjectNotFound) {
			writeError(w, http.StatusNotFound, "project not found")
			return nil, "", "", false
		}
		if err != nil {
			rt.internalError(w, "api: quota: team of project", err)
			return nil, "", "", false
		}
		teamID = t
	}
	return db, scopeID, teamID, true
}

func (rt *Router) handleGetQuota(scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		db, scopeID, teamID, ok := rt.quotaTarget(w, r, scope)
		if !ok {
			return
		}
		caller, err := rt.resolveTeamCaller(r, teamID)
		if err != nil {
			rt.internalError(w, "api: quota: resolve caller", err)
			return
		}
		res, err := rt.buildQuotaResource(r.Context(), db, scope, scopeID, caller.canManage(teamID))
		if err != nil {
			rt.internalError(w, "api: quota: load", err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	}
}

func (rt *Router) buildQuotaResource(ctx context.Context, db quotaStore, scope, scopeID string, canManage bool) (quotaResource, error) {
	explicit, err := db.GetQuota(ctx, scope, scopeID)
	if err != nil {
		return quotaResource{}, err
	}
	usage, err := db.QuotaUsage(ctx, scope, scopeID)
	if err != nil {
		return quotaResource{}, err
	}
	effective := quota.Merge(explicit, rt.quotaDefaults(ctx))
	if scope == quota.ScopeEnvironment {
		if effective, err = rt.environmentCeiling(ctx, db, scopeID, explicit); err != nil {
			return quotaResource{}, err
		}
	}
	return quotaResource{
		Scope: scope, ScopeID: scopeID, Name: rt.quotaScopeName(ctx, scope, scopeID),
		Limits: limitsResource(explicit), Effective: limitsResource(effective),
		Usage: usageResource(usage), Live: rt.quotaLiveUsage(ctx, db, scope, scopeID), WarnPercent: quotaWarnPercent(), CanManage: canManage,
		Headroom: headroomResource(effective, usage),
	}, nil
}

func (rt *Router) handleSetQuota(scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		db, scopeID, teamID, ok := rt.quotaTarget(w, r, scope)
		if !ok {
			return
		}
		caller, err := rt.resolveTeamCaller(r, teamID)
		if err != nil {
			rt.internalError(w, "api: quota: resolve caller", err)
			return
		}
		if !caller.canManage(teamID) {
			writeError(w, http.StatusForbidden, "changing quotas needs the team admin or owner role")
			return
		}
		var body quotaLimitsResource
		if err := decodeJSONBody(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		amounts, err := body.amounts()
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := db.SetQuota(r.Context(), scope, scopeID, amounts); err != nil {
			rt.internalError(w, "api: quota: save", err)
			return
		}
		rt.recordTeamEvent(r, teamID, caller.userID, "quota.updated", scopeID, fmt.Sprintf("%s limits set", scope))
		rt.writeQuotaAfterChange(w, r, db, scope, scopeID, true)
	}
}

func (rt *Router) handleDeleteQuota(scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		db, scopeID, teamID, ok := rt.quotaTarget(w, r, scope)
		if !ok {
			return
		}
		caller, err := rt.resolveTeamCaller(r, teamID)
		if err != nil {
			rt.internalError(w, "api: quota: resolve caller", err)
			return
		}
		if !caller.canManage(teamID) {
			writeError(w, http.StatusForbidden, "changing quotas needs the team admin or owner role")
			return
		}
		if err := db.DeleteQuota(r.Context(), scope, scopeID); err != nil {
			rt.internalError(w, "api: quota: delete", err)
			return
		}
		rt.recordTeamEvent(r, teamID, caller.userID, "quota.cleared", scopeID, fmt.Sprintf("%s limits cleared", scope))
		rt.writeQuotaAfterChange(w, r, db, scope, scopeID, true)
	}
}

func (rt *Router) writeQuotaAfterChange(w http.ResponseWriter, r *http.Request, db quotaStore, scope, scopeID string, canManage bool) {
	res, err := rt.buildQuotaResource(r.Context(), db, scope, scopeID, canManage)
	if err != nil {
		rt.internalError(w, "api: quota: reload", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// environmentCeiling is the lowest ceiling among the environment's own limits
// and its project and team, which is what admission actually enforces.
func (rt *Router) environmentCeiling(ctx context.Context, db quotaStore, envID string, explicit quota.Amounts) (quota.Amounts, error) {
	o, ok := db.(interface {
		TeamOfEnvironment(context.Context, string) (store.ResourceOwner, error)
	})
	if !ok {
		return explicit, nil
	}
	owner, err := o.TeamOfEnvironment(ctx, envID)
	if err != nil {
		return quota.Amounts{}, err
	}
	project, err := rt.effectiveQuota(ctx, db, quota.ScopeProject, owner.ProjectID)
	if err != nil {
		return quota.Amounts{}, err
	}
	team, err := rt.effectiveQuota(ctx, db, quota.ScopeTeam, owner.TeamID)
	if err != nil {
		return quota.Amounts{}, err
	}
	return quota.Lowest(explicit, project, team), nil
}
