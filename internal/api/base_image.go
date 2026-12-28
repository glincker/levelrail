package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/baseimage"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

// BaseImageService is the base image checker the API reads and triggers.
type BaseImageService interface {
	Enabled(ctx context.Context) bool
	List(ctx context.Context, app string) ([]store.BaseImage, error)
	CheckApp(ctx context.Context, app string) error
	ScanPending(ctx context.Context, app string) error
}

// SetBaseImages wires the base image checker; nil keeps the routes at 501.
func (rt *Router) SetBaseImages(s BaseImageService) { rt.baseImages = s }

type forceFreshKey struct{}

// Why a rebuild is not offered.
const (
	baseRebuildNoUpdate    = "no_update"
	baseRebuildNoBuilder   = "no_builder"
	baseRebuildNoGitSource = "no_git_source"
	baseRebuildSource      = "unsupported_source"
	baseRebuildNoCommit    = "no_commit"
	baseRebuildPending     = "deploy_pending"
	baseRebuildProtected   = "protected"
)

var baseRebuildMessages = map[string]string{
	baseRebuildNoUpdate:    "no newer base image is known for the running build",
	baseRebuildNoBuilder:   "builds are not configured on this control plane",
	baseRebuildNoGitSource: "the app has no single git source to rebuild from, redeploy it instead",
	baseRebuildSource:      "the running build did not come from the app's git source, redeploy it instead",
	baseRebuildNoCommit:    "the commit of the running build is not recorded, redeploy it instead",
	baseRebuildPending:     "a deploy for this app is already running or queued",
	baseRebuildProtected:   "deploys to this app need approval: push to the branch so the deploy goes through approval",
}

// baseRebuildSources are the attempts a replay of the stored git source reproduces.
var baseRebuildSources = map[string]bool{
	store.DeployAttemptSourceWebhook:  true,
	store.DeployAttemptSourcePoll:     true,
	store.DeployAttemptSourceSchedule: true,
	store.DeployAttemptSourceManual:   true,
}

var commitSHAPattern = lazyre.New(`^[0-9a-f]{7,64}$`)

type baseImageRebuild struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

type baseImageResponse struct {
	CheckEnabled bool `json:"check_enabled"`
	// Recorded is false until a Dockerfile build of the running release was seen.
	Recorded bool `json:"recorded"`
	baseimage.Report
	Rebuild baseImageRebuild `json:"rebuild"`
}

type baseImageState struct {
	svc    store.DesiredService
	report baseimage.Report
	built  store.DeployAttempt
	reason string
}

func (rt *Router) baseImageState(ctx context.Context, name string) (baseImageState, error) {
	var st baseImageState
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return st, err
	}
	st.svc = *svc
	rows, err := rt.baseImages.List(ctx, name)
	if err != nil {
		return st, err
	}
	st.report = baseimage.Describe(rows, svc.Image)
	attemptID := ""
	for _, r := range rows {
		if r.Image == svc.Image {
			attemptID = r.AttemptID
		}
	}
	st.built, st.reason, err = rt.baseRebuildTarget(ctx, st, attemptID)
	return st, err
}

// baseRebuildTarget finds the attempt to rebuild, or says why there is none.
// Only an exact recorded commit is rebuilt, never a branch head.
func (rt *Router) baseRebuildTarget(ctx context.Context, st baseImageState, attemptID string) (store.DeployAttempt, string, error) {
	var none store.DeployAttempt
	if !st.report.UpdateAvailable {
		return none, baseRebuildNoUpdate, nil
	}
	if rt.builder == nil || rt.deploySafety == nil || rt.gitSources == nil {
		return none, baseRebuildNoBuilder, nil
	}
	gs, err := rt.gitSources.GetGitSource(ctx, st.svc.Name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		return none, baseRebuildNoGitSource, nil
	}
	if err != nil {
		return none, "", err
	}
	if gs.ComposePath != "" || len(gs.Services) > 0 {
		return none, baseRebuildNoGitSource, nil
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, st.svc.Name)
	if err != nil {
		return none, "", err
	}
	if _, pending := pendingAttempt(attempts); pending {
		return none, baseRebuildPending, nil
	}
	for _, a := range attempts {
		if a.ID != attemptID {
			continue
		}
		if !baseRebuildSources[a.Source] {
			return none, baseRebuildSource, nil
		}
		if !commitSHAPattern.MatchString(a.CommitSHA) || !strings.HasSuffix(st.svc.Image, ":"+a.CommitSHA) {
			return none, baseRebuildNoCommit, nil
		}
		_, protected, err := rt.protectedEnvironmentOf(ctx, st.svc.Name)
		if err != nil {
			return none, "", err
		}
		if protected {
			return none, baseRebuildProtected, nil
		}
		return a, "", nil
	}
	return none, baseRebuildNoCommit, nil
}

// loadBaseImage writes the error response itself when it returns false.
func (rt *Router) loadBaseImage(w http.ResponseWriter, r *http.Request) (baseImageState, bool) {
	var st baseImageState
	if rt.baseImages == nil {
		writeError(w, http.StatusNotImplemented, "base image checks are not configured on this control plane")
		return st, false
	}
	st, err := rt.baseImageState(r.Context(), r.PathValue("name"))
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return st, false
	}
	if err != nil {
		rt.internalError(w, "api: load base images failed", err, slog.String("name", r.PathValue("name")))
		return st, false
	}
	return st, true
}

func (rt *Router) writeBaseImage(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.loadBaseImage(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, baseImageResponse{
		CheckEnabled: rt.baseImages.Enabled(r.Context()),
		Recorded:     len(st.report.Images) > 0,
		Report:       st.report,
		Rebuild:      baseImageRebuild{Available: st.reason == "", Reason: st.reason},
	})
}

// handleGetBaseImage returns the base image status of an app.
func (rt *Router) handleGetBaseImage(w http.ResponseWriter, r *http.Request) {
	rt.writeBaseImage(w, r)
}

// handleCheckBaseImage handles POST /api/v1/apps/{name}/base-image/check.
// The findings comparison takes minutes, so it continues after the response.
func (rt *Router) handleCheckBaseImage(w http.ResponseWriter, r *http.Request) {
	if _, ok := rt.loadBaseImage(w, r); !ok {
		return
	}
	name := r.PathValue("name")
	if err := rt.baseImages.CheckApp(r.Context(), name); err != nil {
		if errors.Is(err, baseimage.ErrCheckBusy) {
			writeError(w, http.StatusConflict, "a base image check is already running, try again shortly")
			return
		}
		rt.internalError(w, "api: check base images failed", err, slog.String("name", name))
		return
	}
	bg := context.WithoutCancel(r.Context())
	go func() {
		if err := rt.baseImages.ScanPending(bg, name); err != nil {
			rt.logger.Warn("api: compare base images failed", slog.String("name", name), slog.String("error", err.Error()))
		}
	}()
	rt.writeBaseImage(w, r)
}

// handleRebuildBaseImage handles POST /api/v1/apps/{name}/base-image/rebuild:
// the running commit is built again without cache, gated like a manual deploy.
func (rt *Router) handleRebuildBaseImage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	name := r.PathValue("name")
	var override freezeOverride
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&override); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	st, ok := rt.loadBaseImage(w, r)
	if !ok {
		return
	}
	if st.reason != "" {
		writeError(w, http.StatusConflict, baseRebuildMessages[st.reason])
		return
	}
	note, ok := rt.freezeGate(w, r, name, override)
	if !ok || rt.refuseNodeCritical(ctx, w, st.svc, st.svc.Image, store.DeployAttemptSourceManual) {
		return
	}
	id, err := rt.queueBaseRebuild(ctx, st, deploy.HeldRequest{FreezeNote: note})
	if errors.Is(err, errBaseRebuildRaced) {
		writeError(w, http.StatusConflict, baseRebuildMessages[baseRebuildPending])
		return
	}
	if err != nil {
		rt.internalError(w, "api: queue base image rebuild failed", err, slog.String("name", name))
		return
	}
	rt.logger.Info("api: base image rebuild queued", slog.String("name", name), slog.String("attempt_id", id))
	writeJSON(w, http.StatusAccepted, map[string]string{"app": name, "deploy_id": id})
}

var errBaseRebuildRaced = errors.New("a newer deploy started first")

// queueBaseRebuild fills hr, which carries only the freeze note and rebuild flags, and orders itself with webhook and poller enqueues, as the lost image rebuild does.
func (rt *Router) queueBaseRebuild(ctx context.Context, st baseImageState, hr deploy.HeldRequest) (string, error) {
	rt.gitEnqueueMu.Lock()
	defer rt.gitEnqueueMu.Unlock()
	var cursor store.DeployCursor
	if cur, ok := rt.deploySafety.(interface {
		GetDeployCursor(ctx context.Context, serviceName string) (store.DeployCursor, error)
	}); ok {
		var err error
		if cursor, err = cur.GetDeployCursor(ctx, st.svc.Name); err != nil {
			return "", err
		}
	}
	bg := withRerunOf(context.WithoutCancel(ctx), st.built.ID)
	hr.Kind, hr.Image, hr.ForceFresh = deploy.HeldKindGit, st.svc.Image, true
	hr.CheckoutRef, hr.CommitLabel, hr.CommitSHA = st.built.CommitSHA, st.built.CommitSHA, st.built.CommitSHA
	hr.Branch, hr.Before, hr.CommitAt = st.built.Branch, cursor.Before, cursor.CommitAt
	rt.buildStartMu.Lock()
	if rt.newerDeployStarting(bg, st.svc.Name) {
		rt.buildStartMu.Unlock()
		return "", errBaseRebuildRaced
	}
	id, err := rt.saveQueuedDeploy(bg, st.svc, store.DeployAttemptSourceManual, st.built.Image, hr)
	rt.buildStartMu.Unlock()
	if err != nil {
		return "", err
	}
	rt.kickDeployQueue(bg)
	return id, nil
}

// forgetBaseImages drops a deleted app's base image records.
func (rt *Router) forgetBaseImages(ctx context.Context, name string) {
	// ref: 8210d559b373
	st, ok := rt.apps.(interface {
		DeleteBaseImagesForApp(ctx context.Context, app string) error
	})
	if !ok {
		return
	}
	if err := st.DeleteBaseImagesForApp(ctx, name); err != nil {
		rt.logger.Warn("api: delete app: remove base images failed", slog.String("error", err.Error()), slog.String("name", name))
	}
}
