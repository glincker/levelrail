package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/dbmask"
	"github.com/glincker/levelrail/internal/store"
)

// Audit actions of masking. Details carry column names and row counts, never values.
const (
	AuditActionDatabaseMaskingUpdate = "database.masking.update"
	AuditActionDatabaseBranchMasked  = "database.branch.masked"
)

// WithDatabaseMasker enables masked branches and masked preview copies.
func WithDatabaseMasker(ex dbmask.Executor) Option {
	// ref: 1b97c80343a1
	return func(rt *Router) { rt.databaseMasker = ex }
}

type maskingStore interface {
	SaveMaskingRuleset(ctx context.Context, rs store.MaskingRuleset, rules []store.MaskingRule) (store.MaskingRuleset, error)
	GetLatestMaskingRuleset(ctx context.Context, name string) (store.MaskingRuleset, []store.MaskingRule, bool, error)
	GetMaskingRuleset(ctx context.Context, name string, version int) (store.MaskingRuleset, []store.MaskingRule, error)
}

type databaseMaskingResource struct {
	Database  string        `json:"database"`
	Engine    string        `json:"engine"`
	Supported bool          `json:"supported"`
	Version   int           `json:"version"`
	Rules     []dbmask.Rule `json:"rules"`
	UpdatedBy string        `json:"updated_by,omitempty"`
	UpdatedAt string        `json:"updated_at,omitempty"`
}

type setDatabaseMaskingRequest struct {
	Rules []dbmask.Rule `json:"rules"`
}

// loadMasking resolves the database, its store and its newest rules. Rules live on the tree root.
func (rt *Router) loadMasking(w http.ResponseWriter, r *http.Request) (maskingStore, databaseMaskingResource, bool) {
	var res databaseMaskingResource
	ms, ok := rt.databases.(maskingStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "masking rules are not available on this control plane")
		return nil, res, false
	}
	name := r.PathValue("name")
	d, ok := rt.loadDatabaseForRunner(w, r, name, "api: masking: load database failed")
	if !ok {
		return nil, res, false
	}
	res = databaseMaskingResource{Database: name, Engine: d.Engine, Supported: dbmask.Supported(d.Engine), Rules: []dbmask.Rule{}}
	rs, rows, found, err := ms.GetLatestMaskingRuleset(r.Context(), name)
	if err == nil && found {
		res.Version, res.UpdatedBy, res.UpdatedAt = rs.Version, rs.CreatedBy, rs.CreatedAt
		res.Rules, err = dbmask.FromStored(rows)
	}
	if err != nil {
		rt.internalError(w, "api: masking: read rules failed", err, slog.String("name", name))
		return nil, res, false
	}
	return ms, res, true
}

// handleGetDatabaseMasking handles GET /api/v1/databases/{name}/masking.
func (rt *Router) handleGetDatabaseMasking(w http.ResponseWriter, r *http.Request) {
	if _, res, ok := rt.loadMasking(w, r); ok {
		writeJSON(w, http.StatusOK, res)
	}
}

// handleSetDatabaseMasking handles PUT /api/v1/databases/{name}/masking. It replaces the whole rule list.
func (rt *Router) handleSetDatabaseMasking(w http.ResponseWriter, r *http.Request) {
	var req setDatabaseMaskingRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Rules == nil {
		writeError(w, http.StatusBadRequest, "rules is required; send an empty list to remove all rules")
		return
	}
	rules, err := dbmask.Validate(req.Rules)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Serialized so the weakening check and the new version see the same previous rules.
	defer lockAppName("masking:" + r.PathValue("name"))()
	ms, cur, ok := rt.loadMasking(w, r)
	if !ok {
		return
	}
	if !cur.Supported {
		writeError(w, http.StatusConflict, "masking is only available for postgres, not "+cur.Engine)
		return
	}
	if bs, ok := rt.databases.(branchAPIStore); ok {
		root, isBranch, err := branchTreeRoot(r.Context(), bs, cur.Database)
		if err != nil {
			rt.internalError(w, "api: masking: resolve tree failed", err)
			return
		}
		if isBranch {
			writeError(w, http.StatusConflict, "set masking rules on the source database "+root+", not on a branch")
			return
		}
	}
	weakens := dbmask.Weakens(cur.Rules, rules)
	if weakens && rt.callerIsAgent(r) {
		writeError(w, http.StatusForbidden, "agent tokens may add masking rules but may not remove or change them")
		return
	}
	id, err := newBranchID()
	if err != nil {
		rt.internalError(w, "api: masking: id failed", err)
		return
	}
	rows, err := dbmask.ToStored(rules, newBranchID)
	if err != nil {
		rt.internalError(w, "api: masking: encode rules failed", err)
		return
	}
	rs, err := ms.SaveMaskingRuleset(r.Context(), store.MaskingRuleset{ID: id, DatabaseName: cur.Database, CreatedBy: rt.accessActor(r).id, CreatedAt: time.Now().UTC().Format(time.RFC3339)}, rows)
	if err != nil {
		rt.internalError(w, "api: masking: save rules failed", err, slog.String("name", cur.Database))
		return
	}
	targets := make([]string, 0, len(rules))
	for _, ru := range rules {
		targets = append(targets, ru.Target()+"="+ru.Transform)
	}
	rt.auditBranch(r.Context(), r, AuditActionDatabaseMaskingUpdate, map[string]any{"database": cur.Database, "version": rs.Version, "rules": targets, "weakened": weakens})
	cur.Version, cur.Rules, cur.UpdatedBy, cur.UpdatedAt = rs.Version, rules, rs.CreatedBy, rs.CreatedAt
	writeJSON(w, http.StatusOK, cur)
}

// requireMaskingRules returns the newest non empty ruleset of a tree root, or writes a refusal.
func (rt *Router) requireMaskingRules(w http.ResponseWriter, r *http.Request, root string) (string, int, bool) {
	if rt.databaseMasker == nil {
		writeError(w, http.StatusNotImplemented, "masking is not configured on this control plane")
		return "", 0, false
	}
	plan, err := rt.maskingPlanFor(r.Context(), root)
	if err != nil {
		rt.internalError(w, "api: masking: read rules failed", err, slog.String("name", root))
		return "", 0, false
	}
	if plan == nil {
		writeCodedError(w, http.StatusConflict, "masking_rules_required", "database "+root+" has no masking rules; set them before creating an anonymized branch")
		return "", 0, false
	}
	return plan.rulesetID, plan.version, true
}

// maskingPlan names the ruleset a copy of one database must be masked with.
type maskingPlan struct {
	root      string
	rulesetID string
	version   int
}

// maskingPlanFor is nil without an error only when the tree of source has no rules.
func (rt *Router) maskingPlanFor(ctx context.Context, source string) (*maskingPlan, error) {
	ms, ok := rt.databases.(maskingStore)
	if !ok {
		return nil, nil
	}
	root := source
	if bs, ok := rt.databases.(branchAPIStore); ok {
		var err error
		if root, _, err = branchTreeRoot(ctx, bs, source); err != nil {
			return nil, err
		}
	}
	rs, rows, found, err := ms.GetLatestMaskingRuleset(ctx, root)
	if err != nil {
		return nil, err
	}
	if !found || len(rows) == 0 {
		return nil, nil
	}
	return &maskingPlan{root: root, rulesetID: rs.ID, version: rs.Version}, nil
}

// maskBranchCopy applies the ruleset pinned on the branch row to the branch container only.
func (rt *Router) maskBranchCopy(ctx context.Context, b store.DatabaseBranch, engine string) (string, error) {
	refuse := func(why string) (string, error) { return "", &dbmask.SafeError{Reason: why} }
	ms, ok := rt.databases.(maskingStore)
	if !ok || b.DatabaseName == b.RootName || b.DatabaseName == b.ParentName {
		return refuse("masking is not available for this copy")
	}
	rs, rows, err := ms.GetMaskingRuleset(ctx, b.RootName, b.RulesetVersion)
	if errors.Is(err, store.ErrMaskingRulesetNotFound) || (err == nil && rs.ID != b.RulesetID) {
		return refuse("the masking rules this branch was created with no longer exist")
	}
	if err != nil {
		return "", fmt.Errorf("api: mask branch %q: %w", b.DatabaseName, err)
	}
	rules, err := dbmask.FromStored(rows)
	if err != nil {
		return refuse("the stored masking rules are invalid")
	}
	rep, err := dbmask.Apply(ctx, rt.databaseMasker, engine, databaseContainerName(b.DatabaseName), rules)
	if err != nil {
		return "", err
	}
	rt.auditBranch(ctx, nil, AuditActionDatabaseBranchMasked, map[string]any{"branch": b.DatabaseName, "ruleset_version": rs.Version, "applied": rep})
	return rep.Summary(), nil
}
