package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Fix kinds.
const (
	fixLimits          = "limits"
	fixReadOnlyRoot    = "read_only_root"
	fixEgressAllowlist = "egress_allowlist"
	fixPinDigest       = "pin_digest"
	fixReadiness       = "readiness"

	codeFixNotAvailable = "fix_not_available"
	codeFixChanged      = "fix_changed"
)

// fixByCode is the whole choice of which finding gets which fix.
var fixByCode = map[string]struct{ kind, rule string }{
	policy.CodeLimitsRequired:       {fixLimits, policy.RuleRequireLimits},
	policy.CodeReadOnlyRootRequired: {fixReadOnlyRoot, policy.RuleRequireReadOnlyRoot},
	policy.CodeEgressUnrestricted:   {fixEgressAllowlist, policy.RuleRequireEgressPolicy},
	policy.CodeLatestTag:            {fixPinDigest, policy.RuleForbidLatestTag},
	policy.CodeDigestRequired:       {fixPinDigest, policy.RuleRequireDigest},
	policy.CodeReadinessRequired:    {fixReadiness, policy.RuleRequireReadiness},
}

type policyFix struct {
	Kind              string `json:"kind"`
	Automatic         bool   `json:"automatic"`
	Restarts          bool   `json:"restarts"`
	UnavailableReason string `json:"unavailable_reason,omitempty"`
}

type fixChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// fixPlan is one existing per app write, made with the caller's own credentials.
type fixPlan struct {
	fix          policyFix
	changes      []fixChange
	method, path string
	body         any
	// after is the app as the write would leave it.
	after *store.DesiredService
}

func (p fixPlan) unavailable(reason string) fixPlan {
	// ref: 5eed8e03a4f3
	p.fix.Automatic, p.fix.UnavailableReason = false, reason
	p.method, p.after = "", nil
	return p
}

// hash identifies the exact write and what the preview showed of it.
func (p fixPlan) hash() (string, error) {
	raw, err := json.Marshal([]any{p.fix, p.changes, p.method, p.path, p.body})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// clearsFinding reports that the rule no longer flags the app once written.
func clearsFinding(set policy.Set, rule string, after store.DesiredService) bool {
	r := set[rule]
	r.Mode = policy.ModeEnforce
	return !slices.ContainsFunc(policy.Evaluate(policy.Set{rule: r}, deployPolicySubject(after)), func(v policy.Violation) bool { return v.Rule == rule })
}

func appAPIPath(name, suffix string) string {
	return "/api/v1/apps/" + url.PathEscape(name) + suffix
}

// planPolicyFix works out the write for one finding; ok is false for a finding
// with no fix at all. detail also runs the costly checks a preview needs.
func (rt *Router) planPolicyFix(r *http.Request, svc store.DesiredService, set policy.Set, code string, detail bool) (fixPlan, bool) {
	choice, ok := fixByCode[code]
	p := fixPlan{fix: policyFix{Kind: choice.kind, Automatic: true}}
	switch choice.kind {
	case fixLimits:
		p = rt.planLimitsFix(r, svc, p)
	case fixReadOnlyRoot:
		p = rt.planReadOnlyFix(r, svc, p, detail)
	case fixPinDigest:
		p = rt.planPinFix(r, svc, p)
	case fixReadiness, fixEgressAllowlist:
		// Only the operator knows the path or the hosts, the page links to the setting.
		p.fix.Automatic = false
		return p, true
	}
	// A fix that would leave its own finding open is not offered.
	if p.after != nil && !clearsFinding(set, choice.rule, *p.after) {
		p = p.unavailable("this change would not clear the finding")
	}
	return p, ok
}

// planLimitsFix sets only missing limits, and only from observed usage. No
// restart: the update applies memory and CPU to the running containers.
func (rt *Router) planLimitsFix(r *http.Request, svc store.DesiredService, p fixPlan) fixPlan {
	var rec resourceRecommendationResource
	if err := rt.iacDoer(r).Do(r.Context(), http.MethodGet, appAPIPath(svc.Name, "/resource-recommendation"), nil, &rec); err != nil {
		return p.unavailable("no usage based suggestion can be read for this app")
	}
	cur := advisorLimitsOf(svc)
	next := cur
	// The history covers one server only, so a memory limit is not guessed for spread replicas.
	if cur.MemoryBytes == 0 && len(svc.ReplicaNodes) == 0 && rec.Memory.DataSufficient && rec.Memory.SuggestedLimit > 0 {
		next.MemoryBytes = rec.Memory.SuggestedLimit
		p.changes = append(p.changes, fixChange{Field: "resources.memory_bytes", From: "0", To: strconv.FormatInt(next.MemoryBytes, 10)})
	}
	if cur.NanoCPUs == 0 && rec.CPU.DataSufficient && rec.CPU.SuggestedLimit > 0 {
		next.NanoCPUs = rec.CPU.SuggestedLimit
		p.changes = append(p.changes, fixChange{Field: "resources.nano_cpus", From: "0", To: strconv.FormatInt(next.NanoCPUs, 10)})
	}
	if next.MemoryBytes == 0 || next.NanoCPUs == 0 || len(p.changes) == 0 {
		return p.unavailable("there is not enough observed usage to suggest every missing limit yet")
	}
	after := svc
	after.Resources = resourcesWith(svc.Resources, next)
	p.after = &after
	p.method, p.path, p.body = http.MethodPut, appAPIPath(svc.Name, ""), map[string]any{"resources": after.Resources}
	return p
}

// planReadOnlyFix uses the lock-down suggestion, which names the paths that stay writable.
func (rt *Router) planReadOnlyFix(r *http.Request, svc store.DesiredService, p fixPlan, detail bool) fixPlan {
	p.fix.Restarts = true
	if len(svc.Files) > 0 {
		return p.unavailable("a read-only root cannot be combined with inline files")
	}
	on := true
	after := svc
	after.Resources = &store.ServiceResources{}
	if svc.Resources != nil {
		*after.Resources = *svc.Resources
	}
	after.Resources.ReadOnlyRootfs = &on
	p.after = &after
	if reason := rt.lockdownNotReady(r.Context(), svc); reason != "" {
		return p.unavailable(reason)
	}
	if !detail {
		return p
	}
	var seen appContainerChangesResource
	if err := rt.iacDoer(r).Do(r.Context(), http.MethodGet, appAPIPath(svc.Name, "/container-changes"), nil, &seen); err != nil {
		return p.unavailable("the running container could not be inspected")
	}
	s := seen.Lockdown
	switch {
	case !s.Available:
		return p.unavailable("no lock-down suggestion is available yet")
	case s.Truncated:
		return p.unavailable("the observed paths are truncated, so written paths may be missing")
	case len(s.Blocked) > 0:
		return p.unavailable("the app writes into " + strings.Join(s.Blocked, ", ") + ", which a read-only root would break")
	}
	p.changes = []fixChange{{Field: "read_only_rootfs", From: "false", To: "true"}, {Field: "tmpfs", From: "", To: strings.Join(s.Tmpfs, ", ")}}
	p.method, p.path = http.MethodPost, appAPIPath(svc.Name, "/lockdown")
	p.body = lockdownRequest{Tmpfs: s.Tmpfs, Volumes: s.Volumes}
	return p
}

// lockdownNotReady says why the lock-down suggestion cannot exist yet, without diffing any container.
// It mirrors the refusals of the container changes read, so no fix is offered that would 409.
func (rt *Router) lockdownNotReady(ctx context.Context, svc store.DesiredService) string {
	if _, ok := rt.appK8sTargetOf(ctx, svc.Name); ok || rt.isStaticSiteApp(ctx, svc.Name) {
		return "the app has no local container to inspect"
	}
	if !rt.isLocalNode(svc.NodeID) {
		return "container changes are not supported on remote nodes yet"
	}
	if _, ok := rt.containers.(docker.ContainerDiffer); !ok {
		return "container changes are not available on this control plane"
	}
	states, err := rt.containers.ListByPrefix(ctx, svc.Name+"-")
	if err != nil {
		return "the running container could not be inspected"
	}
	var youngest time.Time
	for _, s := range states {
		if !s.Running || !application.OwnsContainer(svc.Name, s.Name) {
			continue
		}
		if s.Created.IsZero() {
			return "the age of the running container is unknown"
		}
		if s.Created.After(youngest) {
			youngest = s.Created
		}
	}
	if youngest.IsZero() {
		return "the app has no running container"
	}
	minutes := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyContainerLockdownMinAge)
	if time.Since(youngest) < time.Duration(minutes)*time.Minute {
		return fmt.Sprintf("the suggestion is ready once the container has run for %d minutes", minutes)
	}
	return ""
}

// pinnedDeployDigest is the registry digest of the release that runs now, from its
// own deploy record. It never asks a registry what a tag means today.
func (rt *Router) pinnedDeployDigest(r *http.Request, svc store.DesiredService) (string, error) {
	if rt.deployAttempts == nil {
		return "", nil
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(r.Context(), svc.Name)
	if err != nil {
		return "", err
	}
	for _, a := range attempts {
		if a.Status != store.DeployAttemptStatusSucceeded || a.Source == store.DeployAttemptSourceStop {
			continue
		}
		if a.Image != svc.Image || (a.DigestReason != store.DigestReasonResolved && a.DigestReason != store.DigestReasonPullFailedUsingCached) {
			return "", nil
		}
		return a.ImageDigest, nil
	}
	return "", nil
}

func (rt *Router) planPinFix(r *http.Request, svc store.DesiredService, p fixPlan) fixPlan {
	p.fix.Restarts = true
	const unknown = "the registry digest of the running image is not known"
	if docker.ImageDigestOf(svc.Image) != "" {
		return p.unavailable("the image is already pinned by digest")
	}
	digest, err := rt.pinnedDeployDigest(r, svc)
	if err != nil || svc.LocalImageID() != "" {
		return p.unavailable(unknown)
	}
	ref := pinnedImageRef(svc.Image, digest)
	if ref == "" {
		return p.unavailable(unknown)
	}
	after := svc
	after.Image = ref
	p.after = &after
	p.changes = []fixChange{{Field: "image", From: svc.Image, To: ref}}
	p.method, p.path, p.body = http.MethodPost, appAPIPath(svc.Name, "/deploys"), map[string]any{"image": ref}
	return p
}

type policyFixResponse struct {
	App      string      `json:"app"`
	Code     string      `json:"code"`
	Kind     string      `json:"kind"`
	Changes  []fixChange `json:"changes"`
	Restarts bool        `json:"restarts"`
	PlanHash string      `json:"plan_hash"`
	Applied  bool        `json:"applied"`
	DeployID string      `json:"deploy_id,omitempty"`
	// PendingApproval marks a deploy that was requested and waits for an approver.
	PendingApproval bool `json:"pending_approval,omitempty"`
}

// handlePolicyFix handles POST /api/v1/deploy-policies/fixes. It only previews
// unless dry_run is false. An apply needs expected_plan_hash and refuses a plan that
// no longer matches it. The write is the existing endpoint called as the caller, so
// ability, scope, approvals, protection, policy and audit are its own.
func (rt *Router) handlePolicyFix(w http.ResponseWriter, r *http.Request) {
	var body struct {
		App              string `json:"app"`
		Code             string `json:"code"`
		DryRun           *bool  `json:"dry_run"`
		ExpectedPlanHash string `json:"expected_plan_hash"`
	}
	if !decodeReq(w, r, &body) {
		return
	}
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "app not found"), appRef(body.App)) {
		return
	}
	svc, ok := rt.loadExecApp(w, r, body.App)
	if !ok {
		return
	}
	set, err := rt.effectivePolicy(r.Context(), svc.ProjectID, svc.EnvironmentID)
	if err != nil {
		rt.internalError(w, "api: policy fix: load policy", err)
		return
	}
	plan, ok := rt.planPolicyFix(r, *svc, set, body.Code, true)
	switch {
	case !ok:
		writeCodedError(w, http.StatusConflict, codeFixNotAvailable, "there is no fix for this finding")
		return
	case plan.fix.UnavailableReason != "":
		writeCodedError(w, http.StatusConflict, codeFixNotAvailable, plan.fix.UnavailableReason)
		return
	case plan.method == "":
		msg := "add a readiness probe in the app's health settings"
		if plan.fix.Kind == fixEgressAllowlist {
			msg = "choose the allowed hosts in the app's outbound settings, the egress report lists them"
		}
		writeCodedError(w, http.StatusConflict, codeFixNotAvailable, msg)
		return
	}
	hash, err := plan.hash()
	if err != nil {
		rt.internalError(w, "api: policy fix: hash plan", err)
		return
	}
	out := policyFixResponse{App: svc.Name, Code: body.Code, Kind: plan.fix.Kind, Changes: plan.changes, Restarts: plan.fix.Restarts, PlanHash: hash}
	if body.DryRun == nil || *body.DryRun {
		writeJSON(w, http.StatusOK, out)
		return
	}
	if body.ExpectedPlanHash == "" {
		writeError(w, http.StatusBadRequest, "expected_plan_hash is required to apply: preview the fix first")
		return
	}
	if body.ExpectedPlanHash != hash {
		writeCodedError(w, http.StatusConflict, codeFixChanged, "the change is no longer the one that was previewed, preview it again")
		return
	}
	var written struct {
		DeployID        string    `json:"deploy_id"`
		PendingApproval *struct{} `json:"pending_approval"`
	}
	if err := rt.iacDoer(r).Do(r.Context(), plan.method, plan.path, plan.body, &written); err != nil {
		var se *iac.StatusError
		if errors.As(err, &se) {
			writeError(w, se.Status, se.Message)
			return
		}
		rt.internalError(w, "api: policy fix failed", err)
		return
	}
	out.DeployID, out.PendingApproval = written.DeployID, written.PendingApproval != nil
	out.Applied = !out.PendingApproval
	writeJSON(w, http.StatusOK, out)
}
