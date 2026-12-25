package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/envsettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	settingsDiffPaired     = "paired"
	settingsDiffMissingInA = "missing_in_a"
	settingsDiffMissingInB = "missing_in_b"
	settingsDiffCannotPair = "cannot_pair"
)

// Reasons the health check of one app is not copied onto another.
const (
	healthCopyProtectedEnv = "protected_environment"
	healthCopyLocked       = "locked_app"
	healthCopyNoAccess     = "no_write_access"
)

type environmentHealthCopy struct {
	SourceApp  string `json:"source_app"`
	TargetApp  string `json:"target_app"`
	Allowed    bool   `json:"allowed"`
	ReasonCode string `json:"reason_code,omitempty"`
	Reason     string `json:"reason,omitempty"`
	// Before and After are the target's health now and the body to PUT on it.
	Before json.RawMessage `json:"before"`
	After  json.RawMessage `json:"after"`
	// TargetRevision goes back as If-Match; Plan changes when either side does.
	TargetRevision string `json:"target_revision"`
	Plan           string `json:"plan"`
	PortDiffers    bool   `json:"port_differs"`
}

type environmentSettingsDiffApp struct {
	Key        string                 `json:"key"`
	AppA       string                 `json:"app_a,omitempty"`
	AppB       string                 `json:"app_b,omitempty"`
	Status     string                 `json:"status"`
	Items      []envsettings.Item     `json:"items"`
	HealthCopy *environmentHealthCopy `json:"health_copy,omitempty"`
}

type environmentSettingsDiffResource struct {
	ProjectID string                       `json:"project_id"`
	A         environmentResource          `json:"a"`
	B         environmentResource          `json:"b"`
	Apps      []environmentSettingsDiffApp `json:"apps"`
	// Look counts the differences worth a look, unpaired apps included.
	Look int `json:"look"`
}

type serviceProcessReader interface {
	GetServiceProcesses(ctx context.Context, service string) (map[string]spec.Process, error)
}

// handleEnvironmentSettingsDiff handles
// GET /api/v1/projects/{id}/environments/settings-diff?a=&b=.
func (rt *Router) handleEnvironmentSettingsDiff(w http.ResponseWriter, r *http.Request) {
	// ref: 04555f02c829
	aID, bID := r.URL.Query().Get("a"), r.URL.Query().Get("b")
	// Both directions: a plan lists only the apps its own source side cannot pair.
	ab, ok := rt.loadBulkPromotePlan(w, r, aID, bID)
	if !ok {
		return
	}
	ba, ok := rt.loadBulkPromotePlan(w, r, bID, aID)
	if !ok {
		return
	}
	out := environmentSettingsDiffResource{
		ProjectID: ab.project.ID, A: toEnvironmentResource(ab.from), B: toEnvironmentResource(ab.to),
		Apps: []environmentSettingsDiffApp{},
	}

	reverse := map[string]string{}
	for _, p := range ba.pairs {
		reverse[p[0].Name] = p[1].Name
	}
	paired := map[string]bool{}
	var onlyA, onlyB []store.DesiredService
	for _, p := range ab.pairs {
		// A pair holds only when both directions agree, so two apps with one stem are never guessed.
		if reverse[p[1].Name] != p[0].Name {
			onlyA = append(onlyA, p[0])
			continue
		}
		paired[p[1].Name] = true
		row, err := rt.settingsDiffPair(r, ab, p[0], p[1])
		if err != nil {
			rt.internalError(w, "api: environment settings diff failed", err, slog.String("app", p[0].Name))
			return
		}
		out.Apps = append(out.Apps, row)
	}
	onlyA = append(onlyA, ab.missing...)
	for _, p := range ba.pairs {
		if !paired[p[0].Name] {
			onlyB = append(onlyB, p[0])
		}
	}
	onlyB = append(onlyB, ba.missing...)

	stemsA, stemsB := map[string]bool{}, map[string]bool{}
	for _, s := range onlyA {
		stemsA[promotePairKey(s.Name, ab.from.Name)] = true
	}
	for _, s := range onlyB {
		stemsB[promotePairKey(s.Name, ab.to.Name)] = true
	}
	for _, s := range onlyA {
		key := promotePairKey(s.Name, ab.from.Name)
		status := settingsDiffMissingInB
		if stemsB[key] || pairedStem(out.Apps, key) {
			status = settingsDiffCannotPair
		}
		out.Apps = append(out.Apps, environmentSettingsDiffApp{Key: key, AppA: s.Name, Status: status, Items: []envsettings.Item{}})
	}
	for _, s := range onlyB {
		key := promotePairKey(s.Name, ab.to.Name)
		status := settingsDiffMissingInA
		if stemsA[key] || pairedStem(out.Apps, key) {
			status = settingsDiffCannotPair
		}
		out.Apps = append(out.Apps, environmentSettingsDiffApp{Key: key, AppB: s.Name, Status: status, Items: []envsettings.Item{}})
	}

	for _, row := range out.Apps {
		if row.Status != settingsDiffPaired {
			out.Look++
		}
		for _, it := range row.Items {
			if it.Group == envsettings.GroupLook {
				out.Look++
			}
		}
	}
	slices.SortStableFunc(out.Apps, func(x, y environmentSettingsDiffApp) int { return strings.Compare(x.Key, y.Key) })
	writeJSON(w, http.StatusOK, out)
}

func pairedStem(rows []environmentSettingsDiffApp, key string) bool {
	return slices.ContainsFunc(rows, func(row environmentSettingsDiffApp) bool {
		return row.Status == settingsDiffPaired && row.Key == key
	})
}

func (rt *Router) settingsDiffPair(r *http.Request, plan bulkPromotePlan, a, b store.DesiredService) (environmentSettingsDiffApp, error) {
	row := environmentSettingsDiffApp{Key: promotePairKey(a.Name, plan.from.Name), AppA: a.Name, AppB: b.Name, Status: settingsDiffPaired}
	side := func(svc store.DesiredService, env store.Environment) (envsettings.Side, error) {
		s := envsettings.Side{App: svc, Protected: env.Protected || strings.EqualFold(env.Name, "production")}
		if reader, ok := rt.apps.(serviceProcessReader); ok {
			procs, err := reader.GetServiceProcesses(r.Context(), svc.Name)
			if err != nil {
				return s, fmt.Errorf("read processes of %q: %w", svc.Name, err)
			}
			s.Processes = slices.Sorted(maps.Keys(procs))
		}
		return s, nil
	}
	sa, err := side(a, plan.from)
	if err != nil {
		return row, err
	}
	sb, err := side(b, plan.to)
	if err != nil {
		return row, err
	}
	row.Items = envsettings.Diff(sa, sb)
	if row.Items == nil {
		row.Items = []envsettings.Item{}
	}
	switch {
	case envsettings.HasProbes(a.Health) && !envsettings.HasProbes(b.Health):
		row.HealthCopy, err = rt.planHealthCopy(r, a, b)
	case envsettings.HasProbes(b.Health) && !envsettings.HasProbes(a.Health):
		row.HealthCopy, err = rt.planHealthCopy(r, b, a)
	}
	return row, err
}

// planHealthCopy says what PUT .../health on dst would change, and whether it is offered.
// A protected target is refused here, because that endpoint does not hold changes for approval.
func (rt *Router) planHealthCopy(r *http.Request, src, dst store.DesiredService) (*environmentHealthCopy, error) {
	next := store.ServiceHealth{
		Readiness: src.Health.Readiness, Liveness: src.Health.Liveness, Startup: src.Health.Startup,
		ReadyTimeout: src.Health.ReadyTimeout,
	}
	after, err := json.Marshal(next)
	if err != nil {
		return nil, fmt.Errorf("encode health of %q: %w", src.Name, err)
	}
	before, err := json.Marshal(dst.Health)
	if err != nil {
		return nil, fmt.Errorf("encode health of %q: %w", dst.Name, err)
	}
	revision := healthView(dst.Name, dst.Health).Revision
	out := &environmentHealthCopy{
		SourceApp: src.Name, TargetApp: dst.Name, Before: before, After: after,
		TargetRevision: revision, Plan: revision + "-" + healthView(src.Name, src.Health).Revision,
		PortDiffers: src.Port != dst.Port,
	}

	_, held, err := rt.protectedEnvironmentOf(r.Context(), dst.Name)
	if err != nil {
		return nil, fmt.Errorf("check protected environment of %q: %w", dst.Name, err)
	}
	if held {
		out.ReasonCode, out.Reason = healthCopyProtectedEnv, dst.Name+" is in a protected environment: change its health check on its own page"
		return out, nil
	}
	if why := rt.appProtectedReason(r.Context(), dst.Name); why != "" {
		out.ReasonCode, out.Reason = healthCopyLocked, why
		return out, nil
	}
	denied, err := rt.firstDeniedRef(r, AbilityWrite, []resourceRef{appRef(dst.Name)})
	if err != nil {
		return nil, fmt.Errorf("check write access to %q: %w", dst.Name, err)
	}
	if denied != nil {
		out.ReasonCode, out.Reason = healthCopyNoAccess, "your account lacks write access to "+dst.Name
		return out, nil
	}
	out.Allowed = true
	return out, nil
}
