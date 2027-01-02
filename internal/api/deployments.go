package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/failure"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

// deploymentStore is the optional cross-app deployment query surface;
// *store.DB satisfies it.
type deploymentStore interface {
	ListDeployments(ctx context.Context, f store.DeploymentFilter) ([]store.Deployment, string, error)
	ListDeploymentBriefsScoped(ctx context.Context, since time.Time, visibleApps []string, environment, project string) ([]store.DeploymentBrief, error)
}

var errNoDeploymentStore = errors.New("api: deploy attempt store lacks cross-app deployment queries")

type deploymentSteps struct {
	Done        int    `json:"done"`
	Running     int    `json:"running"`
	Failed      int    `json:"failed"`
	FailingStep string `json:"failing_step,omitempty"`
	// Items and Total name the phases of a static build; absent for other deploys.
	Items []staticPhase `json:"items,omitempty"`
	Total int           `json:"total,omitempty"`
}

// deploymentResource is the wire shape for one row of GET /api/v1/deployments.
type deploymentResource struct {
	ID              string              `json:"id"`
	App             string              `json:"app"`
	Status          string              `json:"status"`
	Trigger         string              `json:"trigger"`
	Environment     string              `json:"environment"`
	Image           string              `json:"image"`
	ImageRef        string              `json:"image_ref"`
	ImageDigest     string              `json:"image_digest"`
	DigestReason    string              `json:"digest_reason"`
	RolloutState    string              `json:"rollout_state"`
	CommitSHA       string              `json:"commit_sha"`
	Branch          string              `json:"branch"`
	CommitMessage   string              `json:"commit_message"`
	Author          string              `json:"author"`
	CommitURL       string              `json:"commit_url"`
	PRNumber        *int                `json:"pr_number"`
	StartedAt       time.Time           `json:"started_at"`
	FinishedAt      *time.Time          `json:"finished_at"`
	DurationMS      *int64              `json:"duration_ms"`
	Steps           *deploymentSteps    `json:"steps"`
	ErrorSummary    *string             `json:"error_summary"`
	ReasonCode      string              `json:"reason_code"`
	Reason          string              `json:"reason"`
	RollbackOf      *string             `json:"rollback_of"`
	RolledBackBy    *string             `json:"rolled_back_by"`
	SupersededBy    *string             `json:"superseded_by"`
	IsLive          bool                `json:"is_live"`
	FirstDeploy     bool                `json:"first_deploy"`
	ApprovalID      *string             `json:"approval_id"`
	PreviewImageURL *string             `json:"preview_image_url"`
	SBOMPackages    *int                `json:"sbom_packages"`
	VulnCounts      *supplychain.Counts `json:"vuln_counts"`
	QueuedAt        *time.Time          `json:"queued_at"`
	QueuePosition   *int                `json:"queue_position"`
	WaitReason      *string             `json:"wait_reason"`
	BlockedBy       *string             `json:"blocked_by"`
	CanceledBy      *string             `json:"canceled_by"`
	Note            string              `json:"note,omitempty"`
	Failure         *failure.Failure    `json:"failure,omitempty"`
}

type deploymentListResponse struct {
	Items      []deploymentResource `json:"items"`
	NextCursor string               `json:"next_cursor"`
}

func strOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// deploymentImageRef pins the tag to its digest only when the digest is a
// registry-verified one, otherwise the tag is all that can be claimed.
func deploymentImageRef(image, digest, reason string) string {
	if !strings.HasPrefix(digest, "sha256:") {
		return image
	}
	if reason != store.DigestReasonResolved && reason != store.DigestReasonPinned {
		return image
	}
	repo := image
	if i := strings.LastIndex(image, ":"); i > strings.LastIndex(image, "/") {
		repo = image[:i]
	}
	return repo + "@" + digest
}

// deploymentReasonCode is the attempt's wait reason, or the standing reason a
// poll-started deploy keeps after the queue clears its wait reason.
func deploymentReasonCode(a store.DeployAttempt) string {
	if a.Reason == "" && a.Source == store.DeployAttemptSourcePoll {
		return store.DeployReasonPolled
	}
	return a.Reason
}

func deploymentReasonText(code string) string {
	if strings.HasPrefix(code, store.DeployReasonNodeOffline) {
		return "Waits for its offline server to come back"
	}
	switch code {
	case "":
		return ""
	case errCodeNodeCapacity:
		return "The server was out of room, so nothing was changed"
	case store.DeployReasonFrozen:
		return "Held by a freeze window until it ends"
	case store.DeployReasonSuperseded:
		return "A newer deploy replaced this one"
	case store.DeployReasonStale:
		return "A newer commit had already deployed"
	case store.DeployReasonPolled:
		return "Detected by poll, webhook not received"
	case store.DeployReasonCanceled:
		return "Canceled by an operator before it cut traffic"
	}
	return code
}

func firstLine(s string, limit int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > limit {
		s = s[:limit]
	}
	return s
}

func (rt *Router) toDeploymentResource(d store.Deployment) deploymentResource {
	return rt.toDeploymentResourceWith(d, nil)
}

// toDeploymentResourceWith is toDeploymentResource with phase rows preloaded for a list.
func (rt *Router) toDeploymentResourceWith(d store.Deployment, phaseRows map[string][]store.DeployTraceStep) deploymentResource {
	a := d.Attempt
	res := deploymentResource{
		ID: a.ID, App: a.ServiceName, Status: d.Status, Trigger: d.Trigger, Environment: d.Environment,
		Image: a.Image, ImageRef: deploymentImageRef(a.Image, a.ImageDigest, a.DigestReason),
		ImageDigest: a.ImageDigest, DigestReason: a.DigestReason, RolloutState: a.RolloutState,
		CommitSHA: a.CommitSHA, Branch: a.Branch, CommitMessage: a.CommitMessage, Author: a.Author,
		StartedAt: a.StartedAt, FinishedAt: a.FinishedAt,
		ReasonCode: deploymentReasonCode(a), Reason: deploymentReasonText(deploymentReasonCode(a)),
		RollbackOf: strOrNil(d.RollbackOf), RolledBackBy: strOrNil(d.RolledBackBy), SupersededBy: strOrNil(d.SupersededBy),
		IsLive: d.IsLive, FirstDeploy: d.First, Note: d.Note, QueuedAt: a.QueuedAt, CanceledBy: strOrNil(a.CanceledBy),
	}
	if d.PRNumber > 0 {
		res.PRNumber = &d.PRNumber
	}
	if a.FinishedAt != nil {
		ms := a.FinishedAt.Sub(a.StartedAt).Milliseconds()
		res.DurationMS = &ms
	}
	var failingStep string
	if rt.deployRecorder != nil {
		if sum, ok := rt.deployRecorder.StepSummaryFor(a.ID); ok {
			res.Steps = &deploymentSteps{Done: sum.Done, Running: sum.Running, Failed: sum.Failed, FailingStep: sum.FailingStep}
			failingStep = sum.FailingStep
		}
	}
	if phases := rt.staticPhasesFrom(a, false, phaseRows); phases != nil {
		if res.Steps == nil {
			res.Steps = &deploymentSteps{}
		}
		res.Steps.Items, res.Steps.Total = phases, len(phases)
	}
	if a.Error != "" {
		msg := firstLine(a.Error, 300)
		if failingStep != "" {
			msg = failingStep + ": " + msg
		}
		res.ErrorSummary = &msg
	}
	if f, ok := failure.Classify(attemptFailureInput(a, failingStep), failureOptions()); ok {
		res.Failure = &f
	}
	return res
}

// attachPreviewURLs fills preview_image_url with one preview lookup for
// every distinct app on the page; rows are already scoped to readable apps.
func (rt *Router) attachPreviewURLs(ctx context.Context, items []deploymentResource) {
	if rt.preview == nil {
		return
	}
	seen := make(map[string]bool, len(items))
	var apps []string
	for i := range items {
		if app := items[i].App; !seen[app] {
			seen[app] = true
			apps = append(apps, app)
		}
	}
	byApp := rt.previewImageURLsMany(ctx, apps)
	for i := range items {
		if u, ok := byApp[items[i].App][items[i].ID]; ok {
			items[i].PreviewImageURL = &u
		}
	}
}

// attachSupplyChain fills sbom_packages and vuln_counts with one lookup per page.
func (rt *Router) attachSupplyChain(ctx context.Context, items []deploymentResource) {
	if rt.supplyChain == nil || len(items) == 0 {
		return
	}
	ids := make([]string, 0, len(items))
	for i := range items {
		ids = append(ids, items[i].ID)
	}
	recs := rt.supplyChainRecords(ctx, ids)
	for i := range items {
		if rec, ok := recs[items[i].ID]; ok {
			n, counts := supplyChainRecordSummary(rec)
			items[i].SBOMPackages, items[i].VulnCounts = &n, counts
		}
	}
}

// visibleAppNames returns the apps the caller can read, or nil when every
// app is visible (a caller with no IAM policies and the base read ability).
func (rt *Router) visibleAppNames(r *http.Request) ([]string, error) {
	canRead, filtered, err := rt.callerAppVisibility(r)
	if err != nil {
		return nil, fmt.Errorf("resolve caller visibility: %w", err)
	}
	if !filtered {
		return nil, nil
	}
	svcs, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	names := make([]string, 0, len(svcs))
	// A service that took a stack's name also needs that stack's other members readable.
	sharing := map[string][]string{}
	for _, s := range svcs {
		if s.AppID != "" && s.AppID != s.Name {
			sharing[s.AppID] = append(sharing[s.AppID], s.Name)
		}
	}
	for _, s := range svcs {
		if canRead(s.Name) && stackReadable(s.Name, sharing[s.Name], canRead) {
			names = append(names, s.Name)
		}
	}
	return append(names, visibleStackNames(svcs, canRead)...), nil
}

// handleListDeployments handles GET /api/v1/deployments: deploy attempts
// across every app the caller can read, newest first, cursor paginated.
func (rt *Router) handleListDeployments(w http.ResponseWriter, r *http.Request) {
	ds, ok := rt.deployAttempts.(deploymentStore)
	if !ok {
		rt.internalError(w, "api: list deployments", errNoDeploymentStore)
		return
	}
	f, err := parseDeploymentQuery(r.URL.Query(), time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if f.VisibleApps, err = rt.visibleAppNames(r); err != nil {
		rt.internalError(w, "api: list deployments: visibility", err)
		return
	}
	rows, next, err := rt.listDeploymentsOverlaid(r.Context(), ds, f)
	if errors.Is(err, store.ErrInvalidDeploymentCursor) {
		writeError(w, http.StatusBadRequest, "cursor is not valid")
		return
	}
	if err != nil {
		rt.internalError(w, "api: list deployments failed", err)
		return
	}
	out := deploymentListResponse{Items: make([]deploymentResource, 0, len(rows)), NextCursor: next}
	waits := rt.deploymentWaits(r.Context(), rows)
	phaseRows := rt.preloadStaticPhaseRows(r.Context(), rows)
	for _, d := range rows {
		res := rt.toDeploymentResourceWith(d, phaseRows)
		applyDeploymentWait(&res, waits[d.Attempt.ID])
		out.Items = append(out.Items, res)
	}
	rt.attachPreviewURLs(r.Context(), out.Items)
	rt.attachSupplyChain(r.Context(), out.Items)
	rt.attachCommitURLs(r.Context(), out.Items)
	writeJSON(w, http.StatusOK, out)
}

type deploymentDurations struct {
	MedianMS *int64 `json:"median_ms"`
	P95MS    *int64 `json:"p95_ms"`
	Samples  int    `json:"samples"`
}

type deploymentSummaryResponse struct {
	Window         string                `json:"window"`
	Counts         map[string]int        `json:"counts"`
	InProgress     int                   `json:"in_progress"`
	NeedsAttention int                   `json:"needs_attention"`
	FailureRate24h *float64              `json:"failure_rate_24h"`
	Duration       deploymentDurations   `json:"duration"`
	PerDay         []store.DeploymentDay `json:"per_day"`
}

// handleDeploymentsSummary handles GET /api/v1/deployments/summary?window=24h.
func (rt *Router) handleDeploymentsSummary(w http.ResponseWriter, r *http.Request) {
	ds, ok := rt.deployAttempts.(deploymentStore)
	if !ok {
		rt.internalError(w, "api: deployments summary", errNoDeploymentStore)
		return
	}
	window := 24 * time.Hour
	windowLabel := "24h"
	if raw := r.URL.Query().Get("window"); raw != "" {
		d, err := parseWindowDuration(raw)
		if err != nil || d > deploymentsMaxWindow {
			writeError(w, http.StatusBadRequest, "window must be a duration such as 24h or 7d, at most 30d")
			return
		}
		window, windowLabel = d, raw
	}
	visible, err := rt.visibleAppNames(r)
	if err != nil {
		rt.internalError(w, "api: deployments summary: visibility", err)
		return
	}
	now := time.Now().UTC()
	since := now.Add(-window)
	if first := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -(store.DeploymentSummaryDays - 1)); first.Before(since) {
		since = first
	}
	briefs, err := cachedDeploymentBriefs(r.Context(), ds, since, visible, r.URL.Query().Get("environment"), r.URL.Query().Get("project"), rt.deploySummaryTTL(r.Context()))
	if err != nil {
		rt.internalError(w, "api: deployments summary failed", err)
		return
	}
	s := store.BuildDeploymentSummary(rt.overlayBriefs(r.Context(), briefs), now, window)
	writeJSON(w, http.StatusOK, deploymentSummaryResponse{
		Window: windowLabel, Counts: s.Counts, InProgress: s.InProgress, NeedsAttention: s.NeedsAttention,
		FailureRate24h: s.FailureRate24h,
		Duration:       deploymentDurations{MedianMS: s.MedianMS, P95MS: s.P95MS, Samples: s.FinishedInRange},
		PerDay:         s.PerDay,
	})
}

// visibleStackNames lists compose stacks the caller can read: the stack and
// every member must be readable, since stack rows carry the stack name only.
func visibleStackNames(svcs []store.DesiredService, canRead func(string) bool) []string {
	members := map[string][]string{}
	var order []string
	for _, s := range svcs {
		if s.AppID == "" || s.AppID == s.Name {
			continue
		}
		if _, ok := members[s.AppID]; !ok {
			order = append(order, s.AppID)
		}
		members[s.AppID] = append(members[s.AppID], s.Name)
	}
	var out []string
	for _, stack := range order {
		if stackReadable(stack, members[stack], canRead) {
			out = append(out, stack)
		}
	}
	return out
}

// stackReadable is true only when the caller can read the stack and each member.
func stackReadable(stack string, members []string, canRead func(string) bool) bool {
	if !canRead(stack) {
		return false
	}
	for _, m := range members {
		if !canRead(m) {
			return false
		}
	}
	return true
}

// canReadDeploymentApp is the read gate for a deployment row's app name. A
// service must have its sharing stack mates readable too; a stack name needs
// every member. Any lookup error hides the row.
func (rt *Router) canReadDeploymentApp(ctx context.Context, canRead func(string) bool, name string) bool {
	if !canRead(name) {
		return false
	}
	_, err := rt.apps.GetDesiredService(ctx, name)
	switch {
	case err == nil:
		return rt.otherMembersReadable(ctx, name, func(_, member string) bool { return canRead(member) })
	case errors.Is(err, store.ErrServiceNotFound):
		members, merr := rt.composeMembers(ctx, name)
		if merr != nil {
			return false
		}
		names := make([]string, 0, len(members))
		for _, m := range members {
			names = append(names, m.Name)
		}
		return stackReadable(name, names, canRead)
	}
	return false
}
