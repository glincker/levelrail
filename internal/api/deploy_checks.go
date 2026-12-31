package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/apicontract"
	"github.com/glincker/levelrail/internal/deploysmoke"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// States of a stored API document and of a comparison between two.
const (
	contractFound       = "found"
	contractNoDocument  = "no_document"
	contractUnreachable = "unreachable"
	contractNone        = "none"
	contractCompared    = "compared"
)

type storedContract struct {
	State      string               `json:"state"`
	Message    string               `json:"message,omitempty"`
	Source     string               `json:"source,omitempty"`
	CapturedAt time.Time            `json:"captured_at"`
	Contract   apicontract.Contract `json:"contract"`
}

type storedPage struct {
	CheckedAt time.Time              `json:"checked_at"`
	Page      deploysmoke.PageReport `json:"page"`
}

type contractSide struct {
	DeployID   string     `json:"deploy_id"`
	State      string     `json:"state"`
	Message    string     `json:"message,omitempty"`
	Source     string     `json:"source,omitempty"`
	CapturedAt *time.Time `json:"captured_at"`
	Operations int        `json:"operations"`
}

type apiChangesResource struct {
	// State is compared or none. none means there is nothing to compare.
	State     string               `json:"state"`
	From      *contractSide        `json:"from"`
	To        *contractSide        `json:"to"`
	Breaking  int                  `json:"breaking"`
	Changes   []apicontract.Change `json:"changes"`
	Truncated bool                 `json:"truncated"`
}

type pageCheckResource struct {
	DeployID string `json:"deploy_id"`
	// State is checked, not_html, unreachable or none.
	State     string                  `json:"state"`
	CheckedAt *time.Time              `json:"checked_at"`
	Page      *deploysmoke.PageReport `json:"page"`
}

func contractPaths() []string {
	// ref: 52964524e5c2
	raw := os.Getenv("APP_API_CONTRACT_PATHS")
	if raw == "" {
		raw = "/openapi.json,/swagger.json,/v3/api-docs,/api/openapi.json"
	}
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if p = strings.TrimSpace(p); strings.HasPrefix(p, "/") {
			out = append(out, p)
		}
	}
	return out
}

func (rt *Router) appFetcher(ctx context.Context, svc *store.DesiredService) (deploysmoke.FetchFunc, error) {
	if rt.execRuntime == nil {
		return nil, errors.New("this control plane cannot reach apps")
	}
	runner := deploysmoke.Runner{Runtime: rt.execRuntime, Paths: rt.meshPaths, LocalNodeID: rt.localNodeID}
	return runner.Fetcher(ctx, *svc, envDuration("APP_DEPLOY_CHECK_TIMEOUT", 10*time.Second))
}

// readContract asks the app for its API document. A missing one is not an error.
func (rt *Router) readContract(ctx context.Context, svc *store.DesiredService) storedContract {
	out := storedContract{State: contractNoDocument, CapturedAt: time.Now().UTC()}
	fetch, err := rt.appFetcher(ctx, svc)
	if err != nil {
		out.State, out.Message = contractUnreachable, secretmask.Mask(err.Error())
		return out
	}
	maxBytes := envInt64("APP_API_CONTRACT_MAX_BYTES", 2<<20)
	for _, p := range contractPaths() {
		res, err := fetch(ctx, p, "", maxBytes)
		if err != nil {
			out.State, out.Message = contractUnreachable, err.Error()
			return out
		}
		if res.Status != http.StatusOK {
			continue
		}
		if res.Truncated {
			out.Message = "the document at " + p + " is larger than the size limit"
			continue
		}
		c, err := apicontract.Parse(ctx, res.Body, apicontract.Limits{
			MaxOperations: envInt("APP_API_CONTRACT_MAX_OPERATIONS", 2000),
			MaxRequired:   envInt("APP_API_CONTRACT_MAX_REQUIRED", 200),
			MaxNames:      envInt("APP_API_CONTRACT_MAX_NAMES", 20000),
		}, secretmask.Mask)
		if ctx.Err() != nil {
			out.State, out.Message = contractUnreachable, "reading the document took too long"
			return out
		}
		if err != nil {
			continue
		}
		out.State, out.Message, out.Source, out.Contract = contractFound, "", p, c
		return out
	}
	return out
}

// captureContract reads the app's API document and files it under attemptID. An
// unreachable app stores nothing.
func (rt *Router) captureContract(ctx context.Context, svc *store.DesiredService, attemptID string) (storedContract, error) {
	if rt.appGone(ctx, svc.Name) {
		return storedContract{State: contractUnreachable, Message: "this app was deleted", CapturedAt: time.Now().UTC()}, nil
	}
	if err := rt.saveCheck(svc.Name, attemptID, checkKindAttempt, struct{}{}); err != nil {
		return storedContract{}, err
	}
	c := rt.readContract(ctx, svc)
	var err error
	if c.State != contractUnreachable && !rt.appGone(ctx, svc.Name) {
		err = rt.saveCheck(svc.Name, attemptID, checkKindContract, c)
		if errors.Is(err, errCheckTooLarge) {
			c = storedContract{State: contractNoDocument, Message: "the document at " + c.Source + " is too large to store", CapturedAt: c.CapturedAt}
			err = rt.saveCheck(svc.Name, attemptID, checkKindContract, c)
		}
	}
	return c, errors.Join(err, rt.dropCheck(svc.Name, attemptID, checkKindAttempt))
}

// capturePage checks the app's start page and files the result under attemptID.
func (rt *Router) capturePage(ctx context.Context, svc *store.DesiredService, attemptID string) (storedPage, error) {
	p := rt.readPage(ctx, svc)
	if p.Page.State == deploysmoke.PageUnreachable || rt.appGone(ctx, svc.Name) {
		return p, nil
	}
	return p, rt.saveCheck(svc.Name, attemptID, checkKindPage, p)
}

func (rt *Router) readPage(ctx context.Context, svc *store.DesiredService) storedPage {
	out := storedPage{CheckedAt: time.Now().UTC()}
	fetch, err := rt.appFetcher(ctx, svc)
	if err != nil {
		out.Page = deploysmoke.PageReport{State: deploysmoke.PageUnreachable, Message: secretmask.Mask(err.Error()),
			Insecure: []deploysmoke.InsecureRef{}, Assets: []deploysmoke.PageAsset{}}
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, envDuration("APP_PAGE_CHECK_BUDGET", time.Minute))
	defer cancel()
	out.Page = deploysmoke.CheckPage(ctx, fetch, svc.Domains, deploysmoke.PageLimits{
		MaxAssets:     envInt("APP_PAGE_CHECK_MAX_ASSETS", 30),
		MaxPageBytes:  envInt64("APP_PAGE_CHECK_MAX_PAGE_BYTES", 2<<20),
		MaxAssetBytes: envInt64("APP_PAGE_CHECK_MAX_ASSET_BYTES", 5<<20),
		MaxRefs:       envInt("APP_PAGE_CHECK_MAX_LINKS", 50),
	})
	return out
}

var (
	errCheckRunning = errors.New("a check of this app is already running")
	errChecksBusy   = errors.New("too many deploy checks are running, try again shortly")
)

// deployCheckGate allows one check per app and a few in total.
type deployCheckGate struct {
	once  sync.Once
	slots chan struct{}
	apps  sync.Map
	// lastTick is only used by the sampler.
	lastTick time.Time
}

func (g *deployCheckGate) init() {
	g.once.Do(func() { g.slots = make(chan struct{}, envInt("APP_DEPLOY_CHECK_CONCURRENCY", 2)) })
}

// try claims app and a slot for a check run by hand, without waiting.
func (g *deployCheckGate) try(app string) (func(), error) {
	g.init()
	if _, busy := g.apps.LoadOrStore(app, struct{}{}); busy {
		return nil, errCheckRunning
	}
	select {
	case g.slots <- struct{}{}:
		return func() { g.apps.Delete(app); <-g.slots }, nil
	default:
		g.apps.Delete(app)
		return nil, errChecksBusy
	}
}

// wait is try for the sampler: it queues for a slot, so runs by hand cannot starve it.
func (g *deployCheckGate) wait(ctx context.Context, app string) (func(), error) {
	g.init()
	select {
	case g.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if _, busy := g.apps.LoadOrStore(app, struct{}{}); busy {
		<-g.slots
		return nil, errCheckRunning
	}
	return func() { g.apps.Delete(app); <-g.slots }, nil
}

// checkBudget is the longest all checks of one app may take together.
func checkBudget() time.Duration { return envDuration("APP_DEPLOY_CHECK_BUDGET", time.Minute) }

// sampleDeployChecks checks the pages and API documents of apps whose newest
// deploy finished within the window, or since the last tick began, and has no
// stored result yet. So slow apps cannot push another app out of its window.
func (rt *Router) sampleDeployChecks(ctx context.Context, now time.Time) error {
	apps, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return err
	}
	since := now.Add(-envDuration("APP_DEPLOY_CHECK_WINDOW", 10*time.Minute))
	if last := rt.deployChecks.lastTick; !last.IsZero() && last.Before(since) {
		since = last
	}
	rt.deployChecks.lastTick = now
	var loads []func() error
	for i := range apps {
		svc := &apps[i]
		if svc.Port == 0 || svc.RunsToCompletion() {
			continue
		}
		attempt, err := rt.servingAttempt(ctx, svc)
		if err != nil {
			rt.logger.Warn("api: deploy checks: find the live deploy failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
			continue
		}
		if attempt == nil || attempt.FinishedAt == nil || attempt.FinishedAt.Before(since) {
			continue
		}
		loads = append(loads, func() error {
			release, err := rt.deployChecks.wait(ctx, svc.Name)
			if err != nil {
				return nil // Stopping, or the app is being checked by hand: the next tick looks again.
			}
			defer release()
			checkCtx, cancel := context.WithTimeout(ctx, checkBudget())
			defer cancel()
			rt.captureDeployChecks(checkCtx, svc, attempt.ID)
			return nil
		})
	}
	return runBounded(envInt("APP_DEPLOY_CHECK_CONCURRENCY", 2), loads...)
}

// captureDeployChecks stores what is missing. An app that cannot be reached is
// left for the next tick.
func (rt *Router) captureDeployChecks(ctx context.Context, svc *store.DesiredService, attemptID string) {
	missing := func(kind string) bool {
		var v json.RawMessage
		found, err := rt.loadCheck(svc.Name, attemptID, kind, &v)
		return err == nil && !found
	}
	if missing(checkKindContract) && missing(checkKindAttempt) {
		_, err := rt.captureContract(ctx, svc, attemptID)
		rt.warnSave(svc.Name, err)
	}
	if missing(checkKindPage) {
		_, err := rt.capturePage(ctx, svc, attemptID)
		rt.warnSave(svc.Name, err)
	}
}

func (rt *Router) warnSave(app string, err error) {
	if err != nil {
		rt.logger.Warn("api: deploy checks: save failed", slog.String("name", app), slog.String("error", err.Error()))
	}
}

// RunDeployCheckSampler reads each app's start page and API document after a
// deploy. It never changes a deploy's status.
func (rt *Router) RunDeployCheckSampler(ctx context.Context) {
	if rt.apps == nil || rt.deployAttempts == nil || rt.execRuntime == nil || rt.dataDir == "" {
		return
	}
	every := func(context.Context) time.Duration {
		return envDuration("APP_DEPLOY_CHECK_INTERVAL", time.Minute)
	}
	footprint.AfterVar(ctx, every(ctx), every, func(ctx context.Context) {
		if err := rt.sampleDeployChecks(ctx, time.Now()); err != nil {
			rt.logger.Warn("api: deploy checks: sample failed", slog.String("error", err.Error()))
		}
	})
}

// succeededAttempts lists an app's succeeded deploys, newest first.
func (rt *Router) succeededAttempts(ctx context.Context, app string) ([]store.DeployAttempt, error) {
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, app)
	if err != nil {
		return nil, err
	}
	out := attempts[:0]
	for _, a := range attempts {
		if a.Status == store.DeployAttemptStatusSucceeded {
			out = append(out, a)
		}
	}
	return out, nil
}

func contractSideOf(id string, c storedContract, found bool) *contractSide {
	if !found {
		return &contractSide{DeployID: id, State: contractNone}
	}
	at := c.CapturedAt
	return &contractSide{DeployID: id, State: c.State, Message: c.Message, Source: c.Source, CapturedAt: &at, Operations: len(c.Contract.Operations)}
}

// handleGetAPIChanges handles GET /api/v1/apps/{name}/api-changes: how the
// app's API document changed between two deploys. Without from and to it
// compares the two newest deploys that have a document.
func (rt *Router) handleGetAPIChanges(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.loadAppForGate(w, r)
	if !ok {
		return
	}
	attempts, err := rt.succeededAttempts(r.Context(), svc.Name)
	if err != nil {
		rt.internalError(w, "api: api changes: list attempts", err, slog.String("name", svc.Name))
		return
	}
	fromID, toID := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	at := func(id string) int {
		for i := range attempts {
			if attempts[i].ID == id {
				return i
			}
		}
		return -1
	}
	if (fromID != "" && at(fromID) < 0) || (toID != "" && at(toID) < 0) {
		writeError(w, http.StatusNotFound, "no succeeded deploy of this app has that id")
		return
	}
	var readErr error
	load := func(id string) (storedContract, bool) {
		var c storedContract
		found, err := rt.loadCheck(svc.Name, id, checkKindContract, &c)
		if err != nil {
			readErr = err
		}
		return c, found && err == nil
	}
	withDocument := func(start int) string {
		for i := start; i < len(attempts); i++ {
			if c, ok := load(attempts[i].ID); ok && c.State == contractFound {
				return attempts[i].ID
			}
		}
		return ""
	}
	if toID == "" {
		toID = withDocument(0)
	}
	if fromID == "" && toID != "" {
		fromID = withDocument(at(toID) + 1)
	}
	out := apiChangesResource{State: contractNone, Changes: []apicontract.Change{}}
	var from, to storedContract
	var fromOK, toOK bool
	if fromID != "" {
		from, fromOK = load(fromID)
		out.From = contractSideOf(fromID, from, fromOK)
	}
	if toID != "" {
		to, toOK = load(toID)
		out.To = contractSideOf(toID, to, toOK)
	}
	if readErr != nil {
		rt.internalError(w, "api: api changes: read stored document", readErr, slog.String("name", svc.Name))
		return
	}
	if fromOK && toOK && from.State == contractFound && to.State == contractFound {
		out.State, out.Changes = contractCompared, apicontract.Diff(from.Contract, to.Contract)
		out.Truncated = from.Contract.Partial() || to.Contract.Partial()
		for _, c := range out.Changes {
			if c.Breaking {
				out.Breaking++
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type apiDocumentResource struct {
	DeployID   string                  `json:"deploy_id"`
	Source     string                  `json:"source"`
	CapturedAt time.Time               `json:"captured_at"`
	Operations []apicontract.Operation `json:"operations"`
	Truncated  bool                    `json:"truncated"`
}

// handleGetAPIDocument handles GET /api/v1/apps/{name}/api-document: the
// operations stored for the newest deploy that has a document, or for the one
// named by deploy. Only names and status codes are stored, never values.
func (rt *Router) handleGetAPIDocument(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.loadAppForGate(w, r)
	if !ok {
		return
	}
	attempts, err := rt.succeededAttempts(r.Context(), svc.Name)
	if err != nil {
		rt.internalError(w, "api: api document: list attempts", err, slog.String("name", svc.Name))
		return
	}
	want := r.URL.Query().Get("deploy")
	for _, a := range attempts {
		if want != "" && a.ID != want {
			continue
		}
		var c storedContract
		found, err := rt.loadCheck(svc.Name, a.ID, checkKindContract, &c)
		if err != nil {
			rt.internalError(w, "api: api document: read stored document", err, slog.String("name", svc.Name))
			return
		}
		if found && c.State == contractFound {
			writeJSON(w, http.StatusOK, apiDocumentResource{DeployID: a.ID, Source: c.Source, CapturedAt: c.CapturedAt,
				Operations: c.Contract.Operations, Truncated: c.Contract.Partial()})
			return
		}
	}
	writeError(w, http.StatusNotFound, "no API document is stored for this app, capture one first")
}

// liveAttempt is the app and the deploy it serves now, for a check run by hand.
func (rt *Router) liveAttempt(w http.ResponseWriter, r *http.Request) (*store.DesiredService, *store.DeployAttempt, bool) {
	svc, ok := rt.loadAppForGate(w, r)
	if !ok {
		return nil, nil, false
	}
	if svc.Port == 0 || svc.RunsToCompletion() {
		writeError(w, http.StatusConflict, "this app has no port that stays up, so there is nothing to read")
		return nil, nil, false
	}
	if rt.dataDir == "" || rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "this control plane cannot run deploy checks")
		return nil, nil, false
	}
	attempt, err := rt.servingAttempt(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: deploy checks: find the live deploy", err, slog.String("name", svc.Name))
		return nil, nil, false
	}
	if attempt == nil {
		writeError(w, http.StatusConflict, "this app has no successful deploy of what it runs now")
		return nil, nil, false
	}
	return svc, attempt, true
}

// startManualCheck claims the app for a check run by hand, or answers why it cannot run now.
func (rt *Router) startManualCheck(w http.ResponseWriter, app string) (func(), bool) {
	release, err := rt.deployChecks.try(app)
	if err != nil {
		status := http.StatusConflict
		if errors.Is(err, errChecksBusy) {
			status = http.StatusTooManyRequests
			w.Header().Set("Retry-After", "5")
		}
		writeError(w, status, err.Error())
		return nil, false
	}
	return release, true
}

// handleCaptureAPIContract handles POST /api/v1/apps/{name}/api-changes/capture:
// reads the running app's API document now and files it under its deploy.
func (rt *Router) handleCaptureAPIContract(w http.ResponseWriter, r *http.Request) {
	svc, attempt, ok := rt.liveAttempt(w, r)
	if !ok {
		return
	}
	release, ok := rt.startManualCheck(w, svc.Name)
	if !ok {
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(r.Context(), checkBudget())
	defer cancel()
	c, err := rt.captureContract(ctx, svc, attempt.ID)
	if err != nil {
		rt.internalError(w, "api: api changes: save document", err, slog.String("name", svc.Name))
		return
	}
	writeJSON(w, http.StatusOK, contractSideOf(attempt.ID, c, true))
}

// handleGetPageCheck handles GET /api/v1/apps/{name}/deploys/{deployId}/page-check:
// what the start page check after one deploy found. "latest" works as the id.
func (rt *Router) handleGetPageCheck(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("deployId") == "latest" && !rt.resolveLatestDeployID(w, r) {
		return
	}
	attempt, ok := rt.loadAppAttempt(w, r)
	if !ok {
		return
	}
	var p storedPage
	found, err := rt.loadCheck(attempt.ServiceName, attempt.ID, checkKindPage, &p)
	if err != nil {
		rt.internalError(w, "api: page check: read stored result", err, slog.String("deploy_id", attempt.ID))
		return
	}
	out := pageCheckResource{DeployID: attempt.ID, State: contractNone}
	if found {
		out.State, out.CheckedAt, out.Page = p.Page.State, &p.CheckedAt, &p.Page
	}
	writeJSON(w, http.StatusOK, out)
}

// handleRunPageCheck handles POST /api/v1/apps/{name}/page-check/run: checks
// the running app's start page now and files it under its deploy.
func (rt *Router) handleRunPageCheck(w http.ResponseWriter, r *http.Request) {
	svc, attempt, ok := rt.liveAttempt(w, r)
	if !ok {
		return
	}
	release, ok := rt.startManualCheck(w, svc.Name)
	if !ok {
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(r.Context(), checkBudget())
	defer cancel()
	p, err := rt.capturePage(ctx, svc, attempt.ID)
	if err != nil {
		rt.internalError(w, "api: page check: save result", err, slog.String("name", svc.Name))
		return
	}
	writeJSON(w, http.StatusOK, pageCheckResource{DeployID: attempt.ID, State: p.Page.State, CheckedAt: &p.CheckedAt, Page: &p.Page})
}
