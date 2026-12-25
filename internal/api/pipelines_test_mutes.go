package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	testMuteReasonMax = 500
	testMuteBodyLimit = 4 << 10

	auditActionTestMute   = "pipeline.test.mute"
	auditActionTestUnmute = "pipeline.test.unmute"
)

type pipelineTestMute struct {
	ID        int64     `json:"id"`
	Job       string    `json:"job"`
	Suite     string    `json:"suite,omitempty"`
	Class     string    `json:"class,omitempty"`
	Name      string    `json:"name"`
	Reason    string    `json:"reason"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type pipelineTestMuteRequest struct {
	Reason string `json:"reason"`
	Days   int    `json:"days"`
}

type testIdentity struct{ job, suite, class, name string }

func toTestMute(m store.PipelineTestMute) pipelineTestMute {
	// ref: 9c523aaa00f8
	return pipelineTestMute{ID: m.ID, Job: m.JobKey, Suite: m.Suite, Class: m.Class, Name: m.Name,
		Reason: m.Reason, CreatedBy: m.CreatedBy, CreatedAt: m.CreatedAt, ExpiresAt: m.ExpiresAt}
}

// activeTestMutes returns the pipeline's live mutes and a lookup by test identity.
func (rt *Router) activeTestMutes(ctx context.Context, st pipelineTestHistoryStore, pipelineID string) ([]pipelineTestMute, map[testIdentity]*pipelineTestMute, error) {
	rows, err := st.ListActivePipelineTestMutes(ctx, pipelineID, time.Now())
	if err != nil {
		return nil, nil, err
	}
	list := make([]pipelineTestMute, len(rows))
	byTest := make(map[testIdentity]*pipelineTestMute, len(rows))
	for i, m := range rows {
		list[i] = toTestMute(m)
		byTest[testIdentity{m.JobKey, m.Suite, m.Class, m.Name}] = &list[i]
	}
	return list, byTest, nil
}

func (rt *Router) testMuteMaxDays(ctx context.Context) int {
	return rt.runtimeSettings.Limit(ctx, runtimesettings.KeyPipelineTestMuteMaxDays)
}

// handleMutePipelineTest handles POST .../pipelines/{pname}/tests/{tid}/mute. A mute changes what
// can deploy, so it needs a person.
func (rt *Router) handleMutePipelineTest(w http.ResponseWriter, r *http.Request) {
	if !rt.profileHumanOnly(w, r, "mute a test") {
		return
	}
	if !rt.adoptCallerIsPerson(r) {
		writeError(w, http.StatusForbidden, "muting a test needs a signed-in person or a token owned by one")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("tid"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "test not found")
		return
	}
	req, ok := decodeJSON[pipelineTestMuteRequest](w, r, testMuteBodyLimit, decodeStrict())
	if !ok {
		return
	}
	reason := strings.TrimSpace(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, req.Reason))
	if reason == "" || utf8.RuneCountInString(reason) > testMuteReasonMax {
		writeError(w, http.StatusBadRequest, "reason is required, at most "+strconv.Itoa(testMuteReasonMax)+" characters")
		return
	}
	maxDays := rt.testMuteMaxDays(r.Context())
	if req.Days < 1 || req.Days > maxDays {
		writeError(w, http.StatusBadRequest, "days must be from 1 to "+strconv.Itoa(maxDays))
		return
	}
	st, p, _, ok := rt.testHistoryScope(w, r)
	if !ok {
		return
	}
	test, err := st.GetPipelineTest(r.Context(), p.ID, id)
	if errors.Is(err, store.ErrPipelineTestMuteNotFound) {
		writeError(w, http.StatusNotFound, "test not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: load test failed", err)
		return
	}
	now := time.Now().UTC()
	m, err := st.SavePipelineTestMute(r.Context(), store.PipelineTestMute{
		PipelineID: p.ID, JobKey: test.JobKey, Suite: test.Suite, Class: test.Class, Name: test.Name,
		Reason: reason, CreatedBy: rt.accessActor(r).name, CreatedAt: now, ExpiresAt: now.AddDate(0, 0, req.Days),
	})
	if err != nil {
		rt.internalError(w, "api: save test mute failed", err)
		return
	}
	rt.auditTestMute(r, auditActionTestMute, p, m, http.StatusCreated)
	writeJSON(w, http.StatusCreated, toTestMute(m))
}

// handleUnmutePipelineTest handles DELETE .../pipelines/{pname}/test-mutes/{mid}.
func (rt *Router) handleUnmutePipelineTest(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("mid"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "mute not found")
		return
	}
	st, p, _, ok := rt.testHistoryScope(w, r)
	if !ok {
		return
	}
	m, err := st.DeletePipelineTestMute(r.Context(), p.ID, id)
	if errors.Is(err, store.ErrPipelineTestMuteNotFound) {
		writeError(w, http.StatusNotFound, "mute not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete test mute failed", err)
		return
	}
	rt.auditTestMute(r, auditActionTestUnmute, p, m, http.StatusNoContent)
	w.WriteHeader(http.StatusNoContent)
}

// auditTestMute records which test was muted and why, which the request path does not say.
func (rt *Router) auditTestMute(r *http.Request, action string, p store.Pipeline, m store.PipelineTestMute, status int) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: test mute audit id failed", slog.String("error", err.Error()))
		return
	}
	fields := map[string]string{"app": p.AppName, "pipeline": p.Name, "job": m.JobKey, "suite": m.Suite, "class": m.Class, "test": m.Name}
	if action == auditActionTestMute {
		fields["reason"], fields["expires_at"] = m.Reason, m.ExpiresAt.Format(time.RFC3339)
	}
	detail, _ := json.Marshal(fields)
	a := rt.accessActor(r)
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name, Ability: AbilityDeploy,
		Method: r.Method, Path: r.URL.Path, StatusCode: status, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: action, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: test mute audit save failed", slog.String("error", err.Error()), slog.String("pipeline_id", p.ID))
		return
	}
	rt.emitAuditEvent(entry)
}
