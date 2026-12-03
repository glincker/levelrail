package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	pipelineStatusPrefix   = "/api/v1/hooks/pipeline-status/"
	pipelineStatusTokenLen = 32

	// AuditActionPipelineStatusLinkCreate is the audit event for handing out unauthenticated run status.
	AuditActionPipelineStatusLinkCreate = "pipeline.status_link.create"
	// AuditActionPipelineStatusLinkRevoke is the audit event for withdrawing a run's status links.
	AuditActionPipelineStatusLinkRevoke = "pipeline.status_link.revoke"
)

type pipelineStatusLinkStore interface {
	pipelineReportStore
	CreatePipelineStatusLink(ctx context.Context, tokenHash, runID, by string, now, expires time.Time) error
	ResolvePipelineStatusLink(ctx context.Context, tokenHash string, now time.Time) (string, time.Time, error)
	RevokePipelineStatusLinks(ctx context.Context, runID string, now time.Time) (int64, error)
}

func tokenFingerprint(s string) string {
	// ref: 869e861b8647
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func (rt *Router) statusLinkStore(w http.ResponseWriter) (pipelineStatusLinkStore, bool) {
	st, ok := rt.pipelineStore.(pipelineStatusLinkStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "pipeline status links are not available")
	}
	return st, ok
}

// handleCreatePipelineStatusLink handles POST .../pipeline-runs/{id}/status-link.
func (rt *Router) handleCreatePipelineStatusLink(w http.ResponseWriter, r *http.Request) {
	run, ok := rt.loadOwnedPipelineRun(w, r)
	if !ok {
		return
	}
	st, ok := rt.statusLinkStore(w)
	if !ok {
		return
	}
	if !rt.runtimeSettings.Bool(r.Context(), runtimesettings.KeyPipelineStatusLinks) {
		writeError(w, http.StatusForbidden, "status links are off: turn on the pipelines.status_links setting")
		return
	}
	raw := make([]byte, pipelineStatusTokenLen)
	if _, err := rand.Read(raw); err != nil {
		rt.internalError(w, "api: create status link failed", err)
		return
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := time.Now().UTC()
	expires := now.Add(rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyPipelineStatusLinkTTL))
	if err := st.CreatePipelineStatusLink(r.Context(), tokenFingerprint(token), run.ID, rt.pipelineActor(r), now, expires); err != nil {
		rt.internalError(w, "api: create status link failed", err)
		return
	}
	rt.auditPipelineStatusLink(r, AuditActionPipelineStatusLinkCreate, run, http.StatusCreated, fmt.Sprintf(`{"run_id":%q,"expires_at":%q}`, run.ID, expires.Format(time.RFC3339)))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{
		"path": pipelineStatusPrefix + token, "url": rt.dashboardLink(r.Context(), pipelineStatusPrefix+token), "expires_at": expires,
	})
}

// handleRevokePipelineStatusLinks handles DELETE .../pipeline-runs/{id}/status-link.
func (rt *Router) handleRevokePipelineStatusLinks(w http.ResponseWriter, r *http.Request) {
	run, ok := rt.loadOwnedPipelineRun(w, r)
	if !ok {
		return
	}
	st, ok := rt.statusLinkStore(w)
	if !ok {
		return
	}
	n, err := st.RevokePipelineStatusLinks(r.Context(), run.ID, time.Now().UTC())
	if err != nil {
		rt.internalError(w, "api: revoke status links failed", err)
		return
	}
	rt.auditPipelineStatusLink(r, AuditActionPipelineStatusLinkRevoke, run, http.StatusOK, fmt.Sprintf(`{"run_id":%q,"revoked":%d}`, run.ID, n))
	writeJSON(w, http.StatusOK, map[string]int64{"revoked": n})
}

// auditPipelineStatusLink never records the token or its hash.
func (rt *Router) auditPipelineStatusLink(r *http.Request, action string, run store.PipelineRun, status int, detail string) {
	if rt.auditLog == nil {
		return
	}
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: status link audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityDeploy, Method: r.Method, Path: "/api/v1/apps/" + run.AppName + "/pipeline-runs/" + run.ID + "/status-link", StatusCode: status,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     action,
		Detail:     detail,
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: status link audit save failed", slog.String("error", err.Error()), slog.String("run_id", run.ID))
	}
}

type publicPipelineJob struct {
	Job             string `json:"job"`
	Stage           string `json:"stage"`
	Status          string `json:"status"`
	DurationSeconds int64  `json:"duration_seconds,omitempty"`
}

type publicPipelineStatus struct {
	Number     int                 `json:"run_number"`
	Status     string              `json:"status"`
	CreatedAt  time.Time           `json:"created_at"`
	StartedAt  *time.Time          `json:"started_at,omitempty"`
	FinishedAt *time.Time          `json:"finished_at,omitempty"`
	ExpiresAt  time.Time           `json:"expires_at"`
	Jobs       []publicPipelineJob `json:"jobs"`
}

// handlePublicPipelineStatus handles GET /api/v1/hooks/pipeline-status/{token}.
// Every refusal is the same 404, and the body carries status fields only.
func (rt *Router) handlePublicPipelineStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	notFound := func() { writeError(w, http.StatusNotFound, "status link not found") }
	st, ok := rt.pipelineStore.(pipelineStatusLinkStore)
	if !ok || !rt.runtimeSettings.Bool(r.Context(), runtimesettings.KeyPipelineStatusLinks) {
		notFound()
		return
	}
	runID, expires, err := st.ResolvePipelineStatusLink(r.Context(), tokenFingerprint(r.PathValue("token")), time.Now().UTC())
	if errors.Is(err, store.ErrPipelineStatusLinkNotFound) {
		notFound()
		return
	}
	if err != nil {
		rt.internalError(w, "api: resolve status link failed", err)
		return
	}
	run, err := st.GetPipelineRun(r.Context(), runID)
	if err != nil {
		notFound()
		return
	}
	jobs, err := st.ListPipelineJobs(r.Context(), runID)
	if err != nil {
		rt.internalError(w, "api: load status link jobs failed", err)
		return
	}
	out := publicPipelineStatus{
		Number: run.Number, Status: run.Status, CreatedAt: run.CreatedAt, StartedAt: run.StartedAt,
		FinishedAt: run.FinishedAt, ExpiresAt: expires, Jobs: []publicPipelineJob{},
	}
	for _, j := range jobs {
		p := publicPipelineJob{Job: j.Key, Stage: j.Stage, Status: j.Status}
		if j.StartedAt != nil && j.FinishedAt != nil {
			p.DurationSeconds = int64(j.FinishedAt.Sub(*j.StartedAt).Seconds())
		}
		out.Jobs = append(out.Jobs, p)
	}
	writeJSON(w, http.StatusOK, out)
}
