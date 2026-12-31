package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

const (
	maxIaCBodyBytes = 8 << 20
	maxIaCFiles     = 200
)

var iacSourceRe = lazyre.New(`^[A-Za-z0-9._-]{1,48}$`)

// iacDeps holds the in-process handler apply talks to, built on first use.
type iacDeps struct {
	once sync.Once
	h    http.Handler
}

type iacFile struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

type iacRequest struct {
	Files            []iacFile         `json:"files"`
	Source           string            `json:"source,omitempty"`
	Project          string            `json:"project,omitempty"`
	Prune            bool              `json:"prune,omitempty"`
	Vars             map[string]string `json:"vars,omitempty"`
	Secrets          map[string]string `json:"secrets,omitempty"`
	NoDeploy         bool              `json:"no_deploy,omitempty"`
	ContinueOnError  bool              `json:"continue_on_error,omitempty"`
	ExpectedPlanHash string            `json:"expected_plan_hash,omitempty"`
	Attachments      map[string]string `json:"attachments,omitempty"`
	// confirmDestroy is derived server side from a stack request, never decoded.
	confirmDestroy bool
	// undone are the resources before brings back; only their part of the plan may differ after it.
	undone []iac.ResourceRef
}

type iacPlanResponse struct {
	Plan *iac.Plan `json:"plan,omitempty"`
	// Estimate is omitted when it cannot be computed; the plan never depends on it.
	Estimate *iac.PlanEstimate `json:"estimate,omitempty"`
	Issues   []iac.Issue       `json:"issues,omitempty"`
}

type iacApplyResponse struct {
	Result *iac.ApplyResult `json:"result,omitempty"`
	Issues []iac.Issue      `json:"issues,omitempty"`
}

func (rt *Router) handleIaCSchema(w http.ResponseWriter, _ *http.Request) {
	raw, err := iac.SchemaJSON()
	if err != nil {
		rt.internalError(w, "api: iac schema failed", err)
		return
	}
	w.Header().Set("Content-Type", "application/schema+json")
	_, _ = w.Write(raw)
}

// belowRootOpts marks a caller under the root tier so the plan refuses job
// writes up front instead of failing partway through the apply.
func (rt *Router) belowRootOpts(r *http.Request, opts iac.Options) iac.Options {
	opts.BelowRoot = !rt.callerHasAbility(r, AbilityRoot)
	opts.AppPolicy = rt.iacAppPolicy(r)
	opts.CanWriteApp = rt.iacCanWriteApp(r)
	opts.SourceAccess = rt.iacSourceAccess(r)
	opts.SnapshotAccess = rt.iacSnapshotAccess(r)
	opts.CIGate = rt.iacCIGate(r)
	return opts
}

// iacCanWriteApp asks the same gate a direct write to the app would pass.
func (rt *Router) iacCanWriteApp(r *http.Request) func(app string) bool {
	return rt.callerCan(r, AbilityDeploy)
}

// callerCan checks an app named in a request body, team scope and denies
// included; a failed lookup answers no.
func (rt *Router) callerCan(r *http.Request, ability string) func(app string) bool {
	return func(app string) bool {
		allowed, _, err := rt.callerAppAccess(r, ability)
		if err != nil {
			rt.logger.Warn("api: named app access check failed", slog.String("name", app), slog.String("error", err.Error()))
			return false
		}
		return rt.canReadDeploymentApp(r.Context(), allowed, app)
	}
}

func (rt *Router) iacDoer(r *http.Request) iac.Doer {
	return &loopbackDoer{h: rt.loopbackHandler(), orig: r}
}

func (rt *Router) loopbackHandler() http.Handler {
	rt.iac.once.Do(func() { rt.iac.h = rt.Handler() })
	return rt.iac.h
}

func decodeIaCRequest(w http.ResponseWriter, r *http.Request) (iacRequest, bool) {
	var req iacRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxIaCBodyBytes)).Decode(&req); err != nil {
		writeIaCError(w, http.StatusBadRequest, iac.CodeInvalidRequest, "invalid request body: "+err.Error(), nil)
		return req, false
	}
	if len(req.Files) == 0 || len(req.Files) > maxIaCFiles {
		writeIaCError(w, http.StatusBadRequest, iac.CodeInvalidRequest, "files must hold between 1 and "+strconv.Itoa(maxIaCFiles)+" entries", nil)
		return req, false
	}
	if req.Source != "" && !iacSourceRe.MatchString(req.Source) {
		writeIaCError(w, http.StatusBadRequest, iac.CodeInvalidRequest, "source may hold letters, digits, dots, underscores and hyphens, up to 48 characters", nil)
		return req, false
	}
	if req.Prune && req.Source == "" {
		writeIaCError(w, http.StatusBadRequest, iac.CodeInvalidRequest, "prune needs a source: only resources this source created are ever deleted", nil)
		return req, false
	}
	return req, true
}

func (req iacRequest) build() ([]*iac.Resource, iac.Options, []iac.Issue) {
	sources := make([]iac.Source, len(req.Files))
	for i, f := range req.Files {
		sources[i] = iac.Source{Name: f.Name, Data: []byte(f.Content)}
	}
	opts := iac.Options{Vars: req.Vars, Source: req.Source, Project: req.Project, Secrets: req.Secrets, Prune: req.Prune, NoDeploy: req.NoDeploy, ContinueOnError: req.ContinueOnError, ConfirmDestroy: req.confirmDestroy}
	// Stack revisions keep referenced compose files among the files, so every replay splits them the same way.
	sources, split, issues := iac.SplitComposeRefs(sources)
	if len(issues) > 0 {
		return nil, opts, issues
	}
	if len(req.Attachments) > 0 || len(split) > 0 {
		opts.Attachments = make(map[string][]byte, len(req.Attachments)+len(split))
		for n, c := range req.Attachments {
			opts.Attachments[n] = []byte(c)
		}
		for n, c := range split {
			if prev, dup := opts.Attachments[n]; dup && !bytes.Equal(prev, c) {
				return nil, opts, []iac.Issue{{File: n, Code: iac.CodeInvalidRequest, Message: "compose file " + n + " is sent twice with different content"}}
			}
			opts.Attachments[n] = c
		}
	}
	docs, issues := iac.ParseDocuments(sources)
	if len(issues) > 0 {
		return nil, opts, issues
	}
	if req.Project != "" {
		docs = iac.FilterProject(docs, req.Project)
	}
	res, issues := iac.Build(docs, opts)
	return res, opts, issues
}

func (rt *Router) handleIaCPlan(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeIaCRequest(w, r)
	if !ok {
		return
	}
	if ss := rt.stackStore(); ss != nil && !rt.refuseStackSource(w, r, ss, req.Source) {
		return
	}
	res, opts, issues := req.build()
	opts = rt.belowRootOpts(r, opts)
	if len(issues) > 0 {
		writeIaCInvalid(w, issues)
		return
	}
	st, err := iac.Load(r.Context(), rt.iacDoer(r), res, opts)
	if err != nil {
		rt.internalError(w, "api: iac plan failed", err)
		return
	}
	plan := iac.PlanFor(st, res, opts)
	writeJSON(w, http.StatusOK, iacPlanResponse{Plan: &plan, Estimate: rt.iacPlanEstimate(r, st, res, plan)})
}

func (rt *Router) handleIaCApply(w http.ResponseWriter, r *http.Request) {
	if rt.refuseApply(w, r) {
		return
	}
	req, ok := decodeIaCRequest(w, r)
	if !ok {
		return
	}
	if out, ok := rt.applyIaCRequest(w, r, req, nil); ok {
		writeJSON(w, http.StatusOK, iacApplyResponse{Result: &out})
	}
}

// refuseApply answers when applying is off or the server is locked.
func (rt *Router) refuseApply(w http.ResponseWriter, r *http.Request) bool {
	return !rt.refuseApplyDisabled(w, r) || rt.refuseIfEmergencyLocked(w, r)
}

// applyIaCRequest is the one apply path, shared with the time machine restore.
// before runs after every refusal and before the first write; false stops.
// When ok is false the response is already written.
func (rt *Router) applyIaCRequest(w http.ResponseWriter, r *http.Request, req iacRequest, before func() bool) (out iac.ApplyResult, ok bool) {
	res, opts, issues := req.build()
	opts = rt.belowRootOpts(r, opts)
	if len(issues) > 0 {
		writeIaCInvalid(w, issues)
		return out, false
	}
	expected := req.ExpectedPlanHash
	ss := rt.stackStore()
	if ss != nil && !rt.refuseStackSource(w, r, ss, req.Source) {
		return out, false
	}
	var checked iac.Plan
	if ss != nil || before != nil {
		var ok bool
		if checked, ok = rt.planNow(w, r, res, opts); !ok {
			return out, false
		}
		if err := iac.CheckPlanHash(expected, checked); err != nil {
			if !writePlanHashError(w, err) {
				rt.internalError(w, "api: iac apply failed", err)
			}
			return out, false
		}
		if ss != nil && !rt.refuseStackOwned(w, r, ss, res, checked) {
			return out, false
		}
		// Pin the checked plan so Apply cannot run a different one.
		expected = checked.Hash
	}
	if before != nil && !before() {
		return out, false
	}
	if len(req.undone) > 0 {
		after, ok := rt.planNow(w, r, res, opts)
		if !ok {
			return out, false
		}
		if !iac.SamePlanExcept(checked, after, req.undone) {
			writePlanHashError(w, iac.ErrPlanChanged)
			return out, false
		}
		if ss != nil && !rt.refuseStackOwned(w, r, ss, res, after) {
			return out, false
		}
		expected = after.Hash
	}
	out, err := iac.Apply(r.Context(), rt.iacDoer(r), res, opts, expected)
	if writePlanHashError(w, err) {
		return out, false
	}
	if err != nil {
		rt.internalError(w, "api: iac apply failed", err)
		return out, false
	}
	return out, true
}

// planNow plans res against the live state. When ok is false the response is already written.
func (rt *Router) planNow(w http.ResponseWriter, r *http.Request, res []*iac.Resource, opts iac.Options) (plan iac.Plan, ok bool) {
	st, err := iac.Load(r.Context(), rt.iacDoer(r), res, opts)
	if err != nil {
		rt.internalError(w, "api: iac apply failed", err)
		return plan, false
	}
	return iac.PlanFor(st, res, opts), true
}

// refuseStackSource keeps the legacy route off a stack's managed-by tag, so
// its prune can never bypass the stack's ledger, approval and prune guards.
func (rt *Router) refuseStackSource(w http.ResponseWriter, r *http.Request, ss StackStore, source string) bool {
	if source == "" {
		return true
	}
	for _, name := range []string{source, strings.ToLower(source)} {
		_, err := ss.GetStackByName(r.Context(), name)
		if err == nil {
			writeIaCError(w, http.StatusConflict, iac.CodeOwnershipConflict, fmt.Sprintf("source %q is a stack; change its resources through /api/v1/stacks/%s/apply", source, name), nil)
			return false
		}
		if !errors.Is(err, store.ErrStackNotFound) {
			rt.internalError(w, "api: iac stack lookup failed", err)
			return false
		}
	}
	return true
}

// refuseStackOwned refuses a legacy apply that would change or delete any
// resource a stack ledger owns.
func (rt *Router) refuseStackOwned(w http.ResponseWriter, r *http.Request, ss StackStore, res []*iac.Resource, plan iac.Plan) bool {
	changed := map[string]bool{}
	for _, c := range plan.Changes {
		if c.Action == iac.ActionCreate || c.Action == iac.ActionUpdate || c.Action == iac.ActionDelete {
			changed[c.Key()] = true
		}
	}
	declared := map[string]bool{}
	var refs []iac.LedgerRef
	for _, x := range res {
		declared[x.Key()] = true
		if changed[x.Key()] {
			refs = append(refs, iac.LedgerRefs([]*iac.Resource{x})...)
		}
	}
	for _, c := range plan.Changes {
		if c.Action == iac.ActionDelete && !declared[c.Key()] {
			refs = append(refs, iac.LedgerRef{Kind: c.Kind, Key: c.Key()})
		}
	}
	var owned []string
	for _, ref := range refs {
		_, found, err := ss.GetStackResourceOwner(r.Context(), string(ref.Kind), ref.Key)
		if err != nil {
			rt.internalError(w, "api: iac ledger lookup failed", err)
			return false
		}
		if found {
			owned = append(owned, ref.Key)
		}
	}
	if len(owned) > 0 {
		writeIaCError(w, http.StatusConflict, iac.CodeOwnershipConflict, fmt.Sprintf("these resources belong to a stack and change only through the stack API: %s", strings.Join(owned, ", ")), nil)
		return false
	}
	return true
}

func (rt *Router) handleIaCExport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	opts := iac.ExportOptions{Project: q.Get("project"), App: q.Get("app"), Database: q.Get("database"), Node: q.Get("node"), Settings: q.Get("settings") == "true", Proxy: q.Get("proxy") == "true", Domain: strings.ToLower(strings.TrimSpace(q.Get("domain"))), IncludeEnvValues: q.Get("include_env_values") != "false" && rt.callerHasAbility(r, AbilityReadSensitive)}
	if opts.Settings || opts.Proxy {
		abilities, aerr := rt.callerAbilities(r)
		if aerr != nil || !hasAbilityExactRoot(abilities) {
			writeIaCError(w, http.StatusForbidden, iac.CodePermissionDenied, "exporting settings needs a root caller", nil)
			return
		}
	}
	out, err := iac.Export(r.Context(), rt.iacDoer(r), opts)
	if err != nil {
		var se *iac.StatusError
		if errors.As(err, &se) && se.Status >= 400 && se.Status < 500 {
			writeIaCError(w, se.Status, iacStatusCode(se.Status), se.Message, nil)
			return
		}
		// An aborted caller fails the inner requests too; report the cancel, not their refusals.
		if cerr := r.Context().Err(); cerr != nil {
			err = cerr
		}
		rt.internalError(w, "api: iac export failed", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// loopbackDoer runs REST calls through the full handler chain with the
// caller's own credentials, so every ability and per-resource policy check
// applies exactly as if the caller had made the request themselves.
type loopbackDoer struct {
	h    http.Handler
	orig *http.Request
}

type bufferedResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (b *bufferedResponse) Header() http.Header         { return b.header }
func (b *bufferedResponse) WriteHeader(status int)      { b.status = status }
func (b *bufferedResponse) Write(p []byte) (int, error) { return b.body.Write(p) }

func (l *loopbackDoer) Do(ctx context.Context, method, path string, body, out any) error {
	var rdr io.Reader
	ctype := ""
	if cb, ok := body.(iac.ComposeBody); ok {
		// The context value marks an IaC compose deploy; no HTTP caller can set it.
		rdr, ctype = bytes.NewReader(cb.Data), "application/yaml"
		ctx = context.WithValue(ctx, iacComposeKey{}, iacComposeInput{env: cb.Env})
	} else if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request body: %w", err)
		}
		rdr, ctype = bytes.NewReader(raw), "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, method, path, rdr)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	for _, h := range []string{"Authorization", "Cookie", "User-Agent", "X-Forwarded-For", "X-Real-Ip"} {
		if v := l.orig.Header.Values(h); len(v) > 0 {
			req.Header[h] = v
		}
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	req.RemoteAddr, req.Host, req.TLS = l.orig.RemoteAddr, l.orig.Host, l.orig.TLS
	rec := &bufferedResponse{header: http.Header{}, status: http.StatusOK}
	l.h.ServeHTTP(rec, req)
	if rec.status < 200 || rec.status >= 300 {
		return &iac.StatusError{Status: rec.status, Message: errorMessage(rec.body.Bytes(), rec.status)}
	}
	// A request parked for approval answers 202 but changed nothing, so it must not count as applied.
	var held heldActionResponse
	if rec.status == http.StatusAccepted && json.Unmarshal(rec.body.Bytes(), &held) == nil && held.Held {
		return &iac.StatusError{Status: http.StatusConflict, Message: held.Message}
	}
	if out != nil && rec.body.Len() > 0 {
		if err := json.Unmarshal(rec.body.Bytes(), out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}

func errorMessage(raw []byte, status int) string {
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Error != "" {
		return e.Error
	}
	return http.StatusText(status)
}
