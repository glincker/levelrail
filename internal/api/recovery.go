package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/store"
)

const (
	recoveryKindBackup = "backup"
	recoveryKindMail   = "mail"
	// recoveryKindControlPlane is the backup of this server's own state.
	recoveryKindControlPlane = "control_plane"
	recoveryKindJob          = "job"
	recoveryKindFunction     = "function"
	recoveryKindWebhook      = "webhook"
	recoveryKindPipeline     = "pipeline"
	recoveryKindDeploy       = "deploy"

	recoveryStateOK         = "ok"
	recoveryStateNotChecked = "not_checked"
	recoveryStateNoAccess   = "no_access"
	recoveryStateOff        = "off"

	recoverySucceededSince = "succeeded_since"
	recoveryRunning        = "running"
	recoveryNewerFailure   = "newer_failure"
	recoveryDisabled       = "disabled"
	recoveryProtected      = "protected"
	recoveryNoPermission   = "no_permission"
	recoveryChained        = "chained"
	recoveryGone           = "gone"
	recoveryUnavailable    = "unavailable"

	recoveryDeploys         = "deploys"
	recoveryRunsCommand     = "runs_command"
	recoverySendsCall       = "sends_call"
	recoveryStartsPipelines = "starts_pipelines"
	recoveryUnknown         = "unknown"
	recoveryNewerDeployment = "newer_deployment"

	recoveryStatusInterrupted = "interrupted"

	recoveryDefaultWindow = 24 * time.Hour
	recoveryMaxWindow     = 30 * 24 * time.Hour
	recoveryItemsMax      = 50
	recoveryScanMax       = 500
	recoveryFailureRunes  = 500
)

// recoveryKinds is the order a rerun should follow: backups first, pipelines last because they can deploy.
var recoveryKinds = []string{recoveryKindBackup, recoveryKindControlPlane, recoveryKindMail, recoveryKindJob, recoveryKindFunction, recoveryKindWebhook, recoveryKindDeploy, recoveryKindPipeline}

type recoveryItem struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	RunID    string `json:"run_id,omitempty"`
	App      string `json:"app,omitempty"`
	Database string `json:"database,omitempty"`
	Volume   string `json:"volume,omitempty"`
	// Service is a database service of the compose app in App.
	Service   string `json:"service,omitempty"`
	TargetID  string `json:"target_id,omitempty"`
	ProjectID string `json:"project_id,omitempty"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	// FailedAt is when the failure was recorded, or when a cut off attempt started.
	FailedAt time.Time `json:"failed_at"`
	Failure  string    `json:"failure"`
	// Failures counts the failed attempts in the window behind this row.
	Failures    int      `json:"failures"`
	CanRerun    bool     `json:"can_rerun"`
	Blocked     string   `json:"blocked,omitempty"`
	BlockedText string   `json:"blocked_text,omitempty"`
	SideEffects []string `json:"side_effects"`
	// NeedsPick marks an item that may be rerun only when the user names it, never as part of "all".
	NeedsPick   bool     `json:"needs_pick"`
	PickReasons []string `json:"pick_reasons,omitempty"`
	PickText    string   `json:"pick_text,omitempty"`
	// Rerun is set on a pipeline run that can be rerun.
	Rerun *pipelineRerunEffects `json:"rerun,omitempty"`
}

func (it *recoveryItem) block(code, text string) {
	// ref: bb3bcdd2ef0b
	it.CanRerun, it.Blocked, it.BlockedText = false, code, text
}

type recoveryKindResource struct {
	Kind  string `json:"kind"`
	State string `json:"state"`
	Note  string `json:"note,omitempty"`
	// More is true when further failures may exist that are not listed.
	More  bool           `json:"more"`
	Items []recoveryItem `json:"items"`
}

type recoveryResource struct {
	Since       time.Time `json:"since"`
	Until       time.Time `json:"until"`
	GeneratedAt time.Time `json:"generated_at"`
	Failed      int       `json:"failed"`
	// CanRerun counts the items a plain rerun covers. NeedsPick counts those the user has to name.
	CanRerun   int                    `json:"can_rerun"`
	NeedsPick  int                    `json:"needs_pick"`
	NotChecked []string               `json:"not_checked"`
	Kinds      []recoveryKindResource `json:"kinds"`
}

type recoveryQuery struct {
	since, until time.Time
	kinds        []string
	app          string
}

// has matches the store queries: from since up to, but not including, until.
func (q recoveryQuery) has(t time.Time) bool { return !t.Before(q.since) && t.Before(q.until) }

// recoveryReader reads failures by when they happened. *store.DB implements it.
type recoveryReader interface {
	BackupOwnersSince(ctx context.Context, since time.Time) (apps, databases []string, err error)
	ListBackupHistorySince(ctx context.Context, apps, databases []string, since time.Time, limit int) ([]store.BackupHistory, error)
	DeadInvocationFunctions(ctx context.Context, since, until time.Time) ([]string, error)
	ListDeadFunctionInvocations(ctx context.Context, fns []string, since, until time.Time, limit int) ([]store.FunctionInvocation, error)
	ListDeadEventDeliveries(ctx context.Context, since, until time.Time, limit int) ([]store.EventWebhookDelivery, error)
	FailedPipelineApps(ctx context.Context, since, until time.Time) ([]string, error)
	ListFailedPipelineRuns(ctx context.Context, apps []string, since, until time.Time, limit int) ([]store.FailedPipelineRun, error)
	LaterPipelineRunStatus(ctx context.Context, pipelineID, ref string, number int) (string, error)
}

func recoveryReaderOf(kindStore any) (recoveryReader, error) {
	rd, ok := kindStore.(recoveryReader)
	if !ok {
		return nil, errors.New("this store cannot list failures by time")
	}
	return rd, nil
}

// visibleRecoveryNames keeps what the caller may see and asked for, so hidden names never reach a query or its limit.
func visibleRecoveryNames(names []string, app string, canSee func(string) bool) []string {
	return slices.DeleteFunc(names, func(n string) bool { return (app != "" && n != app) || !canSee(n) })
}

// recoveryScope is what one caller may see and do, loaded once per request.
type recoveryScope struct {
	recoveryQuery
	rt       *Router
	r        *http.Request
	services map[string]store.DesiredService
	canApp   func(string) bool
	canDB    func(string) bool
	allowed  map[string]func(resourceRef) (bool, error)
}

type recoverySource struct {
	on, allowed bool
	read        func(context.Context, *recoveryScope) ([]recoveryItem, bool, error)
}

// handleRecovery lists what failed in a window and whether it can be rerun.
// It reads only. Each kind keeps the access rules of its own list and rerun routes.
func (rt *Router) handleRecovery(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	q, err := parseRecoveryQuery(r, now)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_, _, scope, err := rt.callerScope(r)
	if err != nil {
		rt.internalError(w, "api: recovery: resolve scope", err)
		return
	}
	s, err := rt.newRecoveryScope(r, q)
	if err != nil {
		rt.internalError(w, "api: recovery: resolve access", err)
		return
	}
	// The team gate keeps tenants off the function and webhook routes, so their failures stay off this list too.
	instance := scope.teams == nil || scope.teams.instance
	root := instance && rt.callerHasAbility(r, AbilityRoot)
	sources := map[string]recoverySource{
		recoveryKindControlPlane: {rt.cpBackups != nil || rt.cpDR != nil, root, rt.recoveryControlPlane},
		recoveryKindMail:         {rt.mail.backup != nil && rt.mail.demo == nil && featureOn(experimental.Mail), root, rt.recoveryMail},
		recoveryKindBackup:       {rt.backupHistory != nil, true, rt.recoveryBackups},
		recoveryKindJob:          {rt.scheduledTasks != nil, true, rt.recoveryJobs},
		recoveryKindFunction:     {rt.functionTriggers != nil, instance, rt.recoveryFunctions},
		recoveryKindWebhook:      {rt.eventWebhooks != nil, root, rt.recoveryWebhooks},
		recoveryKindPipeline:     {rt.pipelineStore != nil, true, rt.recoveryPipelines},
		recoveryKindDeploy:       {rt.deployAttempts != nil && rt.gitSources != nil, true, rt.recoveryDeployList},
	}
	out := recoveryResource{Since: q.since, Until: q.until, GeneratedAt: now, NotChecked: []string{}, Kinds: make([]recoveryKindResource, 0, len(q.kinds))}
	for _, kind := range q.kinds {
		src := sources[kind]
		k := recoveryKindResource{Kind: kind, State: recoveryStateOK, Items: []recoveryItem{}}
		switch {
		case !src.allowed:
			k.State, k.Note = recoveryStateNoAccess, "your access does not include this kind"
		case !src.on:
			k.State, k.Note = recoveryStateOff, "this is not set up on this server"
		default:
			items, more, err := src.read(r.Context(), s)
			if err != nil {
				rt.logger.Warn("api: recovery kind failed", slog.String("kind", kind), slog.String("error", err.Error()))
				k.State, k.Note = recoveryStateNotChecked, "this could not be read, so failures may be missing"
				out.NotChecked = append(out.NotChecked, kind)
				break
			}
			k.Items, k.More = append(k.Items, items...), more
		}
		out.Failed += len(k.Items)
		for i := range k.Items {
			switch {
			case !k.Items[i].CanRerun:
			case k.Items[i].NeedsPick:
				out.NeedsPick++
			default:
				out.CanRerun++
			}
		}
		out.Kinds = append(out.Kinds, k)
	}
	writeJSON(w, http.StatusOK, out)
}

func parseRecoveryQuery(r *http.Request, now time.Time) (recoveryQuery, error) {
	v := r.URL.Query()
	q := recoveryQuery{since: now.Add(-recoveryDefaultWindow), until: now, kinds: recoveryKinds, app: v.Get("app")}
	for _, p := range []struct {
		name string
		into *time.Time
	}{{"since", &q.since}, {"until", &q.until}} {
		if raw := v.Get(p.name); raw != "" {
			t, err := parseRecoveryTime(raw, now)
			if err != nil {
				return q, fmt.Errorf("%s must be an RFC3339 time or an age such as 2h or 3d", p.name)
			}
			*p.into = t
		}
	}
	// The store compares whole seconds.
	q.since, q.until = q.since.Truncate(time.Second), q.until.Truncate(time.Second)
	if !q.since.Before(q.until) {
		return q, errors.New("since must be before until")
	}
	if q.until.Sub(q.since) > recoveryMaxWindow {
		return q, errors.New("the window can be at most 30 days")
	}
	if raw := v.Get("kind"); raw != "" {
		want := strings.Split(raw, ",")
		for _, k := range want {
			if !slices.Contains(recoveryKinds, k) {
				return q, errors.New("kind must be one of " + strings.Join(recoveryKinds, ", "))
			}
		}
		q.kinds = slices.DeleteFunc(slices.Clone(recoveryKinds), func(k string) bool { return !slices.Contains(want, k) })
	}
	if q.app != "" {
		q.kinds = slices.DeleteFunc(slices.Clone(q.kinds), func(k string) bool { return k == recoveryKindWebhook || k == recoveryKindControlPlane })
	}
	return q, nil
}

func parseRecoveryTime(raw string, now time.Time) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC(), nil
	}
	if days, ok := strings.CutSuffix(raw, "d"); ok {
		if n, err := strconv.ParseUint(days, 10, 16); err == nil {
			return now.Add(-time.Duration(n) * 24 * time.Hour), nil
		}
	}
	age, err := time.ParseDuration(raw)
	if err != nil {
		return time.Time{}, err
	}
	if age < 0 {
		return time.Time{}, errors.New("negative age")
	}
	return now.Add(-age), nil
}

func (rt *Router) newRecoveryScope(r *http.Request, q recoveryQuery) (*recoveryScope, error) {
	s := &recoveryScope{recoveryQuery: q, rt: rt, r: r, services: map[string]store.DesiredService{}, allowed: map[string]func(resourceRef) (bool, error){}}
	var err error
	if s.canApp, err = rt.appVisibilityFilter(r); err != nil {
		return nil, err
	}
	if s.canDB, err = rt.databaseVisibilityFilter(r); err != nil {
		return nil, err
	}
	for _, a := range []string{AbilityDeploy, AbilityWriteSensitive, AbilityRoot} {
		if s.allowed[a], err = rt.authorizeRefPredicate(r, a); err != nil {
			return nil, err
		}
	}
	svcs, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	for i := range svcs {
		s.services[svcs[i].Name] = svcs[i]
	}
	return s, nil
}

// permit blocks an item the caller may not rerun. The answer is the rerun route's own check.
func (s *recoveryScope) permit(ctx context.Context, it *recoveryItem, ability string, ref resourceRef) error {
	ok, err := s.allowed[ability](ref)
	if err != nil || ok {
		return err
	}
	prefix := resourcePrefixApp
	if ref.kind == refKindDatabase {
		prefix = resourcePrefixDatabase
	}
	env, err := s.rt.environmentForResource(ctx, prefix, ref.id)
	if err != nil {
		return fmt.Errorf("environment of %q: %w", ref.id, err)
	}
	if env != nil && env.Protected && s.rt.callerHasAbility(s.r, ability) {
		it.block(recoveryProtected, "it is in a protected environment, a team admin has to rerun it")
		return nil
	}
	it.block(recoveryNoPermission, "your access does not allow this rerun, it needs "+ability)
	return nil
}

// recoveryRefusal turns the answer a shared check wrote into a code and its message.
func recoveryRefusal(it *recoveryItem, cw *rerunCaptureWriter) error {
	if cw.code >= http.StatusInternalServerError {
		return fmt.Errorf("check answered %d", cw.code)
	}
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(cw.body.Bytes(), &body); err != nil {
		return fmt.Errorf("decode refusal: %w", err)
	}
	code := recoveryUnavailable
	switch cw.code {
	case http.StatusForbidden:
		code = recoveryNoPermission
	case http.StatusNotFound:
		code = recoveryGone
	}
	it.block(code, body.Error)
	return nil
}

// newestRecoveryItems sorts by failure time and applies the per kind limit.
func newestRecoveryItems(items []recoveryItem) (kept []recoveryItem, cut bool) {
	slices.SortStableFunc(items, func(a, b recoveryItem) int {
		return cmp.Or(b.FailedAt.Compare(a.FailedAt), strings.Compare(a.Name+a.ID, b.Name+b.ID))
	})
	if len(items) > recoveryItemsMax {
		return items[:recoveryItemsMax], true
	}
	return items, false
}

func recoveryFailure(text, fallback string) string {
	return truncateRunes(cmp.Or(strings.TrimSpace(text), fallback), recoveryFailureRunes)
}
