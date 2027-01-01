package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/hubs"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sandbox"
	"github.com/glincker/levelrail/internal/store"
)

const sandboxHubBodyLimit = 1 << 16

type sandboxAccountResource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Provider  string `json:"provider"`
	Login     string `json:"login"`
	CreatedAt string `json:"created_at"`
}

type sandboxAccountList struct {
	Accounts []sandboxAccountResource `json:"accounts"`
}

type sandboxAccountRequest struct {
	Name     string `json:"name"`
	Provider string `json:"provider"`
	APIKey   string `json:"api_key"`
}

type sandboxBoxResource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	State     string `json:"state"`
	CreatedAt string `json:"created_at"`
	DeleteAt  string `json:"delete_at"`
	Managed   bool   `json:"managed"`
}

type sandboxBoxList struct {
	Boxes []sandboxBoxResource `json:"boxes"`
	Limit int                  `json:"limit"`
	// Seconds before deletion at which clients offer a snapshot.
	SnapshotPromptSecs int `json:"snapshot_prompt_secs"`
}

type sandboxPlanResponse struct {
	Tier           string  `json:"tier"`
	CardRequired   bool    `json:"card_required"`
	BillingURL     string  `json:"billing_url"`
	MaxBoxes       int     `json:"max_boxes"`
	MaxBoxVCPUs    int     `json:"max_box_vcpus"`
	MaxBoxMemMiB   int     `json:"max_box_mem_mib"`
	MaxBoxDiskGiB  int     `json:"max_box_disk_gib"`
	BoxesInUse     int     `json:"boxes_in_use"`
	CostUSD        float64 `json:"cost_usd"`
	CreditsUSD     float64 `json:"credits_usd"`
	RemainingUSD   float64 `json:"remaining_usd"`
	PeriodEnd      string  `json:"period_end"`
	StartsIncluded int     `json:"starts_included"`
	StartsUsed     int     `json:"starts_used"`
}

const (
	instaBoxDashboardURL = "https://dashboard.instabox.sh/"
	instaBoxCardURL      = "https://dashboard.instabox.sh/card"
)

type sandboxBoxRequest struct {
	Name       string `json:"name"`
	TTLSeconds int    `json:"ttl_seconds"`
	TemplateID string `json:"template_id"`
	SnapshotID string `json:"snapshot_id"`
}

type sandboxForkRequest struct {
	Name       string `json:"name"`
	TTLSeconds int    `json:"ttl_seconds"`
}

type sandboxSnapshotRequest struct {
	Name string `json:"name"`
}

type sandboxSnapshotResource struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Status        string `json:"status"`
	SourceBoxID   string `json:"source_box_id"`
	CreatedAt     string `json:"created_at"`
	RootSizeBytes int64  `json:"root_size_bytes"`
	DataSizeBytes int64  `json:"data_size_bytes"`
}

type sandboxSnapshotList struct {
	Snapshots []sandboxSnapshotResource `json:"snapshots"`
}

type sandboxTemplateResource struct {
	ID          string `json:"id"`
	TemplateID  string `json:"template_id"`
	Version     string `json:"version"`
	Description string `json:"description"`
	OS          string `json:"os"`
	Default     bool   `json:"default"`
	Latest      bool   `json:"latest"`
	Available   bool   `json:"available"`
	Reason      string `json:"reason"`
}

type sandboxTemplateList struct {
	Templates []sandboxTemplateResource `json:"templates"`
}

type sandboxOperationResource struct {
	Type      string `json:"type"`
	State     string `json:"state"`
	Trigger   string `json:"trigger"`
	ErrorCode string `json:"error_code"`
	CreatedAt string `json:"created_at"`
}

type sandboxLogsResponse struct {
	State              string                     `json:"state"`
	Console            string                     `json:"console"`
	ConsoleTruncated   bool                       `json:"console_truncated"`
	ConsoleUnavailable string                     `json:"console_unavailable"`
	Operations         []sandboxOperationResource `json:"operations"`
}

type sandboxExecRequest struct {
	Command        string `json:"command"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

type sandboxExecResponse struct {
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	ExitCode  int    `json:"exit_code"`
	TimedOut  bool   `json:"timed_out"`
	Truncated bool   `json:"truncated"`
}

type sandboxPortRequest struct {
	Port   int    `json:"port"`
	Access string `json:"access"`
}

type sandboxPortResponse struct {
	URL      string `json:"url"`
	Access   string `json:"access"`
	TokenURL string `json:"token_url"`
}

// WithSandboxHub enables /api/v1/sandbox.
func WithSandboxHub(s *sandbox.Service) Option {
	// ref: c64172f9d5cd
	return func(rt *Router) { rt.sandboxHub = s }
}

// sandboxHubStore adapts the database to the hub's account store.
type sandboxHubStore struct{ db *store.DB }

// SandboxHubStore returns the account store the sandbox hub runs on.
func SandboxHubStore(db *store.DB) sandbox.Store { return sandboxHubStore{db: db} }

// sandboxHubStoreError translates the database's errors into the hub's.
func sandboxHubStoreError(err error) error {
	switch {
	case errors.Is(err, store.ErrSandboxAccountNotFound):
		return sandbox.ErrAccountNotFound
	case errors.Is(err, store.ErrSandboxAccountExists):
		return sandbox.ErrAccountExists
	}
	return err
}

func (s sandboxHubStore) CreateSandboxAccount(ctx context.Context, a sandbox.Account) error {
	return sandboxHubStoreError(s.db.CreateSandboxAccount(ctx, store.SandboxAccount(a)))
}

func (s sandboxHubStore) ListSandboxAccounts(ctx context.Context) ([]sandbox.Account, error) {
	rows, err := s.db.ListSandboxAccounts(ctx)
	if err != nil {
		return nil, sandboxHubStoreError(err)
	}
	out := make([]sandbox.Account, 0, len(rows))
	for _, a := range rows {
		out = append(out, sandbox.Account(a))
	}
	return out, nil
}

func (s sandboxHubStore) GetSandboxAccount(ctx context.Context, id string) (*sandbox.Account, error) {
	a, err := s.db.GetSandboxAccount(ctx, id)
	if err != nil {
		return nil, sandboxHubStoreError(err)
	}
	out := sandbox.Account(*a)
	return &out, nil
}

func (s sandboxHubStore) DeleteSandboxAccount(ctx context.Context, id string) error {
	return sandboxHubStoreError(s.db.DeleteSandboxAccount(ctx, id))
}

func sandboxTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func sandboxAccountJSON(a sandbox.Account) sandboxAccountResource {
	return sandboxAccountResource{ID: a.ID, Name: a.Name, Provider: a.Provider, Login: a.Login, CreatedAt: sandboxTime(a.CreatedAt)}
}

func sandboxBoxJSON(b sandbox.Box) sandboxBoxResource {
	return sandboxBoxResource{ID: b.ID, Name: b.Name, State: b.State, CreatedAt: sandboxTime(b.CreatedAt), DeleteAt: sandboxTime(b.DeleteAt), Managed: b.Managed}
}

func (rt *Router) sandboxSetting(ctx context.Context, key string, def int) int {
	if rt.runtimeSettings != nil {
		if n := rt.runtimeSettings.Int(ctx, key); n > 0 {
			return n
		}
	}
	return def
}

// sandboxHubOr501 also spends one unit of the provider rate limit when the request reaches the provider.
func (rt *Router) sandboxHubOr501(w http.ResponseWriter, r *http.Request, callsProvider bool) (*sandbox.Service, bool) {
	if rt.sandboxHub == nil {
		writeError(w, http.StatusNotImplemented, "sandboxes are not configured on this control plane (no master key set)")
		return nil, false
	}
	if callsProvider {
		if err := rt.sandboxHub.Allow(r.PathValue("id"), rt.sandboxSetting(r.Context(), runtimesettings.KeyInstaBoxCallsPerMinute, 60)); err != nil {
			rt.sandboxError(w, "api: sandbox", err)
			return nil, false
		}
	}
	return rt.sandboxHub, true
}

// sandboxError never answers 401 or 403 for a provider refusal: the dashboard would read that as its own session.
func (rt *Router) sandboxError(w http.ResponseWriter, msg string, err error) {
	text := strings.TrimPrefix(err.Error(), "sandbox: ")
	status, code := 0, ""
	var pe *sandbox.ProviderError
	if errors.As(err, &pe) {
		code = pe.Code
		if pe.RetryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(pe.RetryAfter))
		}
	}
	switch {
	case errors.Is(err, sandbox.ErrCardRequired), errors.Is(err, sandbox.ErrAllowanceEnded):
		status = http.StatusPaymentRequired
	case errors.Is(err, sandbox.ErrTemplateNotAllowed):
		status = http.StatusBadRequest
	case errors.Is(err, sandbox.ErrConflict), errors.Is(err, sandbox.ErrForkUnavailable):
		status = http.StatusConflict
	case errors.Is(err, sandbox.ErrConcurrency):
		status = http.StatusTooManyRequests
	case errors.Is(err, sandbox.ErrInvalid), errors.Is(err, sandbox.ErrRejected), errors.Is(err, sandbox.ErrKeyRejected), errors.Is(err, sandbox.ErrForbidden):
		status = http.StatusBadRequest
	case errors.Is(err, sandbox.ErrAccountNotFound):
		status, text = http.StatusNotFound, "no such sandbox account"
	case errors.Is(err, sandbox.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, sandbox.ErrAccountExists):
		status, text = http.StatusConflict, "a sandbox account with this name already exists"
	case errors.Is(err, sandbox.ErrLimit), errors.Is(err, sandbox.ErrQuota), errors.Is(err, sandbox.ErrNotOurs), errors.Is(err, sandbox.ErrConfirmSnapshot),
		errors.Is(err, sandbox.ErrSnapshotNotOurs):
		status = http.StatusConflict
	case errors.Is(err, sandbox.ErrRateLimited):
		status = http.StatusTooManyRequests
	case errors.Is(err, sandbox.ErrUnreachable), errors.Is(err, sandbox.ErrNotPrivate):
		status = http.StatusBadGateway
	default:
		rt.internalError(w, msg, err)
		return
	}
	if code != "" {
		writeJSON(w, status, apiError{Error: text, Code: code, RequestID: w.Header().Get(requestIDHeader)})
		return
	}
	writeError(w, status, text)
}

func (rt *Router) handleListSandboxAccounts(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.sandboxHubOr501(w, r, false)
	if !ok {
		return
	}
	accounts, err := svc.Accounts(r.Context())
	if err != nil {
		rt.sandboxError(w, "api: list sandbox accounts", err)
		return
	}
	out := sandboxAccountList{Accounts: make([]sandboxAccountResource, 0, len(accounts))}
	for _, a := range accounts {
		out.Accounts = append(out.Accounts, sandboxAccountJSON(a))
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleAddSandboxAccount(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.sandboxHubOr501(w, r, true)
	if !ok {
		return
	}
	req, ok := decodeJSON[sandboxAccountRequest](w, r, sandboxHubBodyLimit)
	if !ok {
		return
	}
	a, err := svc.AddAccount(r.Context(), req.Name, req.Provider, req.APIKey)
	if err != nil {
		rt.sandboxError(w, "api: add sandbox account", err)
		return
	}
	rt.auditCloud(r, "sandbox.account.add", map[string]any{"account": a.ID, "provider": a.Provider})
	writeJSON(w, http.StatusCreated, sandboxAccountJSON(a))
}

func (rt *Router) handleRemoveSandboxAccount(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.sandboxHubOr501(w, r, false)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if err := svc.RemoveAccount(r.Context(), id); err != nil {
		rt.sandboxError(w, "api: remove sandbox account", err)
		return
	}
	rt.auditCloud(r, "sandbox.account.remove", map[string]any{"account": id})
	w.WriteHeader(http.StatusNoContent)
}

func (rt *Router) handleGetSandboxPlan(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.sandboxHubOr501(w, r, true)
	if !ok {
		return
	}
	p, err := svc.Plan(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.sandboxError(w, "api: get sandbox plan", err)
		return
	}
	billing := instaBoxDashboardURL
	if p.CardRequired {
		billing = instaBoxCardURL
	}
	writeJSON(w, http.StatusOK, sandboxPlanResponse{Tier: p.Tier, CardRequired: p.CardRequired, BillingURL: billing,
		MaxBoxes: p.MaxBoxes, MaxBoxVCPUs: p.MaxBoxVCPUs, MaxBoxMemMiB: p.MaxBoxMemMiB, MaxBoxDiskGiB: p.MaxBoxDiskGiB,
		BoxesInUse: p.BoxesInUse, CostUSD: p.CostUSD, CreditsUSD: p.CreditsUSD, RemainingUSD: p.RemainingUSD,
		PeriodEnd: p.PeriodEnd, StartsIncluded: p.StartsIncl, StartsUsed: p.StartsUsed})
}

// sandboxBoxLimit is the plan's box limit, capped by our setting; the setting alone when usage cannot be read.
func (rt *Router) sandboxBoxLimit(ctx context.Context, svc *sandbox.Service, account string) int {
	limit := rt.sandboxSetting(ctx, runtimesettings.KeyInstaBoxMaxBoxes, 3)
	if p, err := svc.Plan(ctx, account); err == nil && p.MaxBoxes > 0 {
		limit = min(limit, p.MaxBoxes)
	}
	return limit
}

func (rt *Router) handleListSandboxBoxes(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.sandboxHubOr501(w, r, true)
	if !ok {
		return
	}
	boxes, err := svc.Boxes(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.sandboxError(w, "api: list sandbox boxes", err)
		return
	}
	out := sandboxBoxList{Boxes: make([]sandboxBoxResource, 0, len(boxes)), Limit: rt.sandboxBoxLimit(r.Context(), svc, r.PathValue("id")),
		SnapshotPromptSecs: rt.sandboxSetting(r.Context(), runtimesettings.KeyInstaBoxSnapshotPrompt, 600)}
	for _, b := range boxes {
		out.Boxes = append(out.Boxes, sandboxBoxJSON(b))
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleListSandboxTemplates(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.sandboxHubOr501(w, r, true)
	if !ok {
		return
	}
	list, err := svc.Templates(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.sandboxError(w, "api: list sandbox templates", err)
		return
	}
	out := sandboxTemplateList{Templates: make([]sandboxTemplateResource, 0, len(list))}
	for _, t := range list {
		out.Templates = append(out.Templates, sandboxTemplateResource{ID: t.ID, TemplateID: t.Ref(), Version: t.Version,
			Description: t.Description, OS: t.OS, Default: t.Default, Latest: t.Latest, Available: t.Available, Reason: t.Reason})
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handlePauseSandboxBox(w http.ResponseWriter, r *http.Request) {
	rt.changeSandboxBox(w, r, "pause", (*sandbox.Service).Pause)
}

func (rt *Router) handleResumeSandboxBox(w http.ResponseWriter, r *http.Request) {
	rt.changeSandboxBox(w, r, "resume", (*sandbox.Service).Resume)
}

func (rt *Router) changeSandboxBox(w http.ResponseWriter, r *http.Request, verb string,
	change func(*sandbox.Service, context.Context, string, string, string) (sandbox.Box, error)) {
	svc, ok := rt.sandboxHubOr501(w, r, true)
	if !ok {
		return
	}
	account, box := r.PathValue("id"), r.PathValue("box")
	b, err := change(svc, r.Context(), account, box, r.URL.Query().Get("confirm"))
	if err != nil {
		rt.sandboxError(w, "api: "+verb+" sandbox box", err)
		return
	}
	rt.auditCloud(r.WithContext(context.WithoutCancel(r.Context())), "sandbox.box."+verb, map[string]any{"account": account, "box": box})
	writeJSON(w, http.StatusOK, sandboxBoxJSON(b))
}

// handleSandboxBoxLogs never logs the console: it may hold credentials.
func (rt *Router) handleSandboxBoxLogs(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.sandboxHubOr501(w, r, true)
	if !ok {
		return
	}
	tail := 0
	if raw := r.URL.Query().Get("tail"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n == 0 {
			writeError(w, http.StatusBadRequest, "tail must be from 1 to 5000")
			return
		}
		tail = n
	}
	l, err := svc.Logs(r.Context(), r.PathValue("id"), r.PathValue("box"), tail, r.URL.Query().Get("confirm"))
	if err != nil {
		rt.sandboxError(w, "api: sandbox box logs", err)
		return
	}
	out := sandboxLogsResponse{State: l.State, Console: l.Console, ConsoleTruncated: l.ConsoleTruncated,
		ConsoleUnavailable: l.ConsoleUnavailable, Operations: make([]sandboxOperationResource, 0, len(l.Operations))}
	for _, o := range l.Operations {
		out.Operations = append(out.Operations, sandboxOperationResource{Type: o.Type, State: o.State, Trigger: o.Trigger, ErrorCode: o.ErrorCode, CreatedAt: sandboxTime(o.CreatedAt)})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleCreateSandboxBox(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.sandboxHubOr501(w, r, true)
	if !ok {
		return
	}
	req, ok := decodeJSON[sandboxBoxRequest](w, r, sandboxHubBodyLimit)
	if !ok {
		return
	}
	ctx, account := r.Context(), r.PathValue("id")
	if req.TemplateID != "" && req.SnapshotID != "" {
		writeError(w, http.StatusBadRequest, "give template_id or snapshot_id, not both")
		return
	}
	defaultTTL := rt.sandboxSetting(ctx, runtimesettings.KeyInstaBoxDefaultTTLSecs, 3600)
	maxBoxes := rt.sandboxSetting(ctx, runtimesettings.KeyInstaBoxMaxBoxes, 3)
	var b sandbox.Box
	var err error
	if req.SnapshotID != "" {
		b, err = svc.CreateBoxFromSnapshot(ctx, account, req.Name, req.SnapshotID, req.TTLSeconds, defaultTTL, maxBoxes, r.URL.Query().Get("confirm"))
	} else {
		b, err = svc.CreateBox(ctx, account, req.Name, req.TemplateID, req.TTLSeconds, defaultTTL, maxBoxes)
	}
	if err != nil {
		rt.sandboxError(w, "api: create sandbox box", err)
		return
	}
	rt.auditCloud(r.WithContext(context.WithoutCancel(ctx)), "sandbox.box.create", map[string]any{"account": account, "box": b.ID})
	writeJSON(w, http.StatusCreated, sandboxBoxJSON(b))
}

func sandboxSnapshotJSON(s sandbox.Snapshot) sandboxSnapshotResource {
	return sandboxSnapshotResource{ID: s.ID, Name: s.Name, Status: s.Status, SourceBoxID: s.SourceBoxID,
		CreatedAt: sandboxTime(s.CreatedAt), RootSizeBytes: s.RootSizeBytes, DataSizeBytes: s.DataSizeBytes}
}

func (rt *Router) handleForkSandboxBox(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.sandboxHubOr501(w, r, true)
	if !ok {
		return
	}
	req, ok := decodeJSON[sandboxForkRequest](w, r, sandboxHubBodyLimit)
	if !ok {
		return
	}
	ctx, account, box := r.Context(), r.PathValue("id"), r.PathValue("box")
	b, err := svc.Fork(ctx, account, box, req.Name, req.TTLSeconds,
		rt.sandboxSetting(ctx, runtimesettings.KeyInstaBoxDefaultTTLSecs, 3600),
		rt.sandboxSetting(ctx, runtimesettings.KeyInstaBoxMaxBoxes, 3), r.URL.Query().Get("confirm"))
	if err != nil {
		rt.sandboxError(w, "api: fork sandbox box", err)
		return
	}
	rt.auditCloud(r.WithContext(context.WithoutCancel(ctx)), "sandbox.box.fork", map[string]any{"account": account, "box": box, "fork": b.ID})
	writeJSON(w, http.StatusCreated, sandboxBoxJSON(b))
}

func (rt *Router) handleSaveSandboxSnapshot(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.sandboxHubOr501(w, r, true)
	if !ok {
		return
	}
	req, ok := decodeJSON[sandboxSnapshotRequest](w, r, sandboxHubBodyLimit)
	if !ok {
		return
	}
	account, box := r.PathValue("id"), r.PathValue("box")
	snap, err := svc.SaveSnapshot(r.Context(), account, box, req.Name, r.URL.Query().Get("confirm"))
	if err != nil {
		rt.sandboxError(w, "api: save sandbox snapshot", err)
		return
	}
	rt.auditCloud(r.WithContext(context.WithoutCancel(r.Context())), "sandbox.snapshot.save", map[string]any{"account": account, "box": box, "snapshot": snap.ID})
	writeJSON(w, http.StatusCreated, sandboxSnapshotJSON(snap))
}

func (rt *Router) handleListSandboxSnapshots(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.sandboxHubOr501(w, r, true)
	if !ok {
		return
	}
	list, err := svc.Snapshots(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.sandboxError(w, "api: list sandbox snapshots", err)
		return
	}
	out := sandboxSnapshotList{Snapshots: make([]sandboxSnapshotResource, 0, len(list))}
	for _, s := range list {
		out.Snapshots = append(out.Snapshots, sandboxSnapshotJSON(s))
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleDeleteSandboxSnapshot(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.sandboxHubOr501(w, r, true)
	if !ok {
		return
	}
	account, snapshot := r.PathValue("id"), r.PathValue("snapshot")
	err := svc.DeleteSnapshot(r.Context(), account, snapshot, r.URL.Query().Get("confirm"))
	// A lost reply can follow a delete that happened, so it is recorded as unconfirmed.
	if unconfirmed := sandbox.Unconfirmed(err); err == nil || unconfirmed {
		rt.auditCloud(r.WithContext(context.WithoutCancel(r.Context())), "sandbox.snapshot.delete", map[string]any{"account": account, "snapshot": snapshot, "unconfirmed": unconfirmed})
	}
	if err != nil {
		rt.sandboxError(w, "api: delete sandbox snapshot", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleExecSandboxBox never records the command or its output: either may hold credentials.
func (rt *Router) handleExecSandboxBox(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.sandboxHubOr501(w, r, true)
	if !ok {
		return
	}
	req, ok := decodeJSON[sandboxExecRequest](w, r, sandboxHubBodyLimit)
	if !ok {
		return
	}
	account, box := r.PathValue("id"), r.PathValue("box")
	res, err := svc.Exec(r.Context(), account, box, req.Command, req.TimeoutSeconds,
		rt.sandboxSetting(r.Context(), runtimesettings.KeyInstaBoxMaxExecs, 4), r.URL.Query().Get("confirm"))
	// Failed attempts count too: a lost reply can follow a command that ran.
	rt.auditCloud(r, "sandbox.box.exec", map[string]any{"account": account, "box": box, "failed": err != nil})
	if err != nil {
		rt.sandboxError(w, "api: exec in sandbox box", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, sandboxExecResponse{Stdout: res.Stdout, Stderr: res.Stderr, ExitCode: res.ExitCode, TimedOut: res.TimedOut, Truncated: res.Truncated})
}

func (rt *Router) handleExposeSandboxPort(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.sandboxHubOr501(w, r, true)
	if !ok {
		return
	}
	req, ok := decodeJSON[sandboxPortRequest](w, r, sandboxHubBodyLimit)
	if !ok {
		return
	}
	account, box := r.PathValue("id"), r.PathValue("box")
	requested := req.Access
	if requested == "" {
		requested = "private"
	}
	p, err := svc.Expose(r.Context(), account, box, req.Port, requested, r.URL.Query().Get("confirm"))
	refused := errors.Is(err, sandbox.ErrNotPrivate)
	if err == nil || refused || p.Unconfirmed {
		rt.auditCloud(r, "sandbox.box.expose", map[string]any{"account": account, "box": box,
			"port": req.Port, "requested": requested, "access": p.Access, "refused": refused, "unpublished": p.Unpublished, "unconfirmed": p.Unconfirmed})
	}
	if err != nil {
		rt.sandboxError(w, "api: expose sandbox port", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, sandboxPortResponse{URL: p.URL, Access: p.Access, TokenURL: p.TokenURL})
}

func (rt *Router) handleCloseSandboxPort(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.sandboxHubOr501(w, r, true)
	if !ok {
		return
	}
	account, box := r.PathValue("id"), r.PathValue("box")
	port, err := strconv.Atoi(r.PathValue("port"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "port must be a number")
		return
	}
	err = svc.ClosePort(r.Context(), account, box, port, r.URL.Query().Get("confirm"))
	// A lost reply can follow a close that happened, so it is recorded as unconfirmed.
	if unconfirmed := sandbox.Unconfirmed(err); err == nil || unconfirmed {
		rt.auditCloud(r.WithContext(context.WithoutCancel(r.Context())), "sandbox.box.unexpose", map[string]any{"account": account, "box": box, "port": port, "unconfirmed": unconfirmed})
	}
	if err != nil {
		rt.sandboxError(w, "api: close sandbox port", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (rt *Router) handleDeleteSandboxBox(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.sandboxHubOr501(w, r, true)
	if !ok {
		return
	}
	account, box := r.PathValue("id"), r.PathValue("box")
	err := svc.DeleteBox(r.Context(), account, box, r.URL.Query().Get("confirm"))
	// A lost reply can follow a delete that happened, so it is recorded as unconfirmed.
	if unconfirmed := sandbox.Unconfirmed(err); err == nil || unconfirmed {
		rt.auditCloud(r.WithContext(context.WithoutCancel(r.Context())), "sandbox.box.delete", map[string]any{"account": account, "box": box, "unconfirmed": unconfirmed})
	}
	if err != nil {
		rt.sandboxError(w, "api: delete sandbox box", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// instaboxHubSource reports the connected accounts without calling the provider.
type instaboxHubSource struct{ rt *Router }

func (instaboxHubSource) ID() string { return sandbox.ProviderInstaBox }

func (instaboxHubSource) InventoryKinds() []string { return nil }

func (instaboxHubSource) Sync(context.Context) error { return hubs.ErrUnsupported }

func (instaboxHubSource) Drift(context.Context) (int, error) { return 0, hubs.ErrUnsupported }

func (s instaboxHubSource) Status(ctx context.Context, full bool) hubStatus {
	out := hubStatus{ID: sandbox.ProviderInstaBox, Status: hubStatusDisconnected}
	if s.rt.sandboxHub == nil {
		return out
	}
	accounts, err := s.rt.sandboxHub.Accounts(ctx)
	if err != nil {
		degradeHub(&out, "stored accounts could not be read")
		return out
	}
	if len(accounts) == 0 {
		return out
	}
	out.Connected, out.Status = true, hubStatusOK
	if full {
		out.Summary = map[string]int{"accounts": len(accounts)}
	}
	return out
}
