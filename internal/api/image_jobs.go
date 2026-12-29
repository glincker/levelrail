package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagejob"
	"github.com/glincker/levelrail/internal/quota"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

const (
	auditActionImageJobStart  = "image_jobs.start"
	auditActionImageJobCancel = "image_jobs.cancel"
	auditActionImageJobFinish = "image_jobs.finish"

	imageJobIDPrefix  = "ij_"
	imageJobBodyLimit = 1 << 20

	errCodeImageJobEnvironment = "environment_needs_approval"
)

// imageJobStore is the store side of image jobs; *store.DB satisfies it.
type imageJobStore interface {
	CreateImageJob(ctx context.Context, j store.ImageJob, keep int) error
	UpdateImageJob(ctx context.Context, j store.ImageJob) error
	GetImageJob(ctx context.Context, projectID, id string) (store.ImageJob, error)
	ListImageJobs(ctx context.Context, projectID string) ([]store.ImageJob, error)
	ListUnfinishedImageJobs(ctx context.Context) ([]store.ImageJob, error)
}

type createImageJobRequest struct {
	Image string `json:"image"`
	// Command is an exact argv that replaces the entrypoint and command of the image. Empty runs the image as it is.
	Command []string `json:"command,omitempty"`
	// EnvironmentID picks the environment whose rules and limits apply. Empty uses the project default.
	EnvironmentID string            `json:"environment_id,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
	// Secrets are variables whose values are hidden in the output. No value of a job is ever stored.
	Secrets        map[string]string `json:"secrets,omitempty"`
	MemoryLimitMB  int               `json:"memory_limit_mb,omitempty"`
	CPULimitMillis int               `json:"cpu_limit_millis,omitempty"`
	TimeoutSeconds int               `json:"timeout_seconds,omitempty"`
	// RegistryCredential is the name of a saved registry credential for a private image.
	RegistryCredential string `json:"registry_credential,omitempty"`
}

type imageJobResource struct {
	ID            string `json:"id"`
	ProjectID     string `json:"project_id"`
	EnvironmentID string `json:"environment_id,omitempty"`
	Image         string `json:"image"`
	// ImageRef is what ran, pinned to the digest the image had at the start.
	ImageRef string `json:"image_ref"`
	Command  string `json:"command,omitempty"`
	// CommandWithheld is set when the caller may not read the command without read_sensitive.
	CommandWithheld bool `json:"command_withheld,omitempty"`
	// EnvNames are the variable names the job got, never their values.
	EnvNames       []string `json:"env_names"`
	MemoryLimitMB  int      `json:"memory_limit_mb"`
	CPULimitMillis int      `json:"cpu_limit_millis"`
	TimeoutSeconds int      `json:"timeout_seconds"`
	// Status is starting, running, succeeded, failed, timed_out, cancelled or interrupted.
	Status   string `json:"status"`
	Reason   string `json:"reason,omitempty"`
	ExitCode *int   `json:"exit_code,omitempty"`
	Output   string `json:"output,omitempty"`
	// OutputStart is how many bytes of output came before Output, because only the end is kept.
	OutputStart int64 `json:"output_start,omitempty"`
	// OutputWithheld is set when there is output the caller may not read without read_sensitive.
	OutputWithheld bool   `json:"output_withheld,omitempty"`
	CreatedBy      string `json:"created_by,omitempty"`
	CreatedAt      string `json:"created_at"`
	StartedAt      string `json:"started_at,omitempty"`
	FinishedAt     string `json:"finished_at,omitempty"`
}

// toImageJobResource leaves the output out; only the single job route adds it.
func toImageJobResource(j store.ImageJob) imageJobResource {
	// ref: f3d8ea782e6f
	return imageJobResource{
		ID: j.ID, ProjectID: j.ProjectID, EnvironmentID: j.EnvironmentID, Image: j.Image, ImageRef: j.ImageRef, Command: j.Command,
		EnvNames: append([]string{}, j.EnvNames...), MemoryLimitMB: j.MemoryLimitMB, CPULimitMillis: j.CPULimitMillis,
		TimeoutSeconds: j.TimeoutSeconds, Status: j.Status, Reason: j.Reason, ExitCode: j.ExitCode,
		CreatedBy: j.CreatedBy, CreatedAt: j.CreatedAt, StartedAt: j.StartedAt, FinishedAt: j.FinishedAt,
	}
}

func (rt *Router) imageJobs(w http.ResponseWriter) (imageJobStore, bool) {
	s, ok := rt.databases.(imageJobStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "image jobs are not available on this control plane")
	}
	return s, ok
}

// handleStartImageJob runs an image once in a project, without an app. It answers 202 once every check
// passed; the image is pulled after that.
func (rt *Router) handleStartImageJob(w http.ResponseWriter, r *http.Request) {
	js, ok := rt.imageJobs(w)
	if !ok {
		return
	}
	projectID := r.PathValue("id")
	if _, err := rt.lookupProjectRef(r.Context(), projectID); errors.Is(err, store.ErrProjectNotFound) {
		writeError(w, http.StatusNotFound, "project not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: start image job: load project failed", err, slog.String("project_id", projectID))
		return
	}
	req, ok := decodeJSON[createImageJobRequest](w, r, imageJobBodyLimit)
	if !ok {
		return
	}
	if msg := rt.imageJobRequestError(r.Context(), &req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if rt.refuseIfEmergencyLocked(w, r) {
		return
	}
	env, ok := rt.imageJobEnvironment(w, r, projectID, req.EnvironmentID)
	if !ok || !rt.imageJobNotFrozen(w, r, projectID, env) {
		return
	}
	limits, ok := rt.imageJobLimits(w, r, env.ID, req)
	if !ok {
		return
	}
	runtime, ok := rt.imageJobRuntime(w)
	if !ok || rt.imageJobServerFull(w, r) {
		return
	}
	image, auth, ok := rt.imageJobImage(w, r, req)
	if !ok || !rt.imageJobPolicy(w, r, projectID, env.ID, image, limits) {
		return
	}

	id, err := newImageJobID()
	if err != nil {
		rt.internalError(w, "api: start image job: generate id failed", err)
		return
	}
	instance, err := rt.debugCopyInstance(r.Context())
	if err != nil {
		rt.internalError(w, "api: start image job: read instance id failed", err)
		return
	}
	runCtx, cancel := context.WithCancelCause(context.WithoutCancel(r.Context()))
	run := &imageJobRun{projectID: projectID, envID: env.ID, memoryBytes: limits.memoryBytes(), nanoCPUs: limits.nanoCPUs(), cancel: cancel}
	if !rt.reserveImageJob(w, r, id, run) {
		cancel(nil)
		return
	}
	mask := imageJobMask(req)
	row := store.ImageJob{
		ID: id, ProjectID: projectID, EnvironmentID: env.ID, Image: req.Image, ImageRef: image, Command: imageJobCommandText(req.Command, mask),
		EnvNames: imageJobEnvNames(req), MemoryLimitMB: limits.memoryMB, CPULimitMillis: limits.cpuMillis, TimeoutSeconds: int(limits.timeout.Seconds()),
		Status: store.ImageJobStarting, CreatedBy: rt.callerDisplayName(r), CreatedAt: store.ImageJobTime(time.Now()),
	}
	if err := js.CreateImageJob(r.Context(), row, rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyImageJobsHistoryKeep)); err != nil {
		imageJobRuns.release(id)
		cancel(nil)
		rt.internalError(w, "api: start image job: save failed", err, slog.String("project_id", projectID))
		return
	}
	rt.auditImageJob(r.Context(), r, auditActionImageJobStart, row, http.StatusAccepted)
	spec := imagejob.Spec{
		Name: rt.imageJobContainer(id), Image: image, Auth: auth, Command: req.Command, Env: imageJobEnv(req), Labels: imageJobLabels(id, instance),
		MemoryBytes: run.memoryBytes, NanoCPUs: run.nanoCPUs, Timeout: limits.timeout,
		PullTimeout: rt.imageJobSeconds(r.Context(), runtimesettings.KeyImageJobsPullTimeout),
		OutputBytes: oneShotOutputTail(), Mask: mask,
	}
	go func() { //nolint:gosec // the request ends long before the job does
		defer cancel(nil)
		defer imageJobRuns.release(id)
		rt.runImageJob(runCtx, js, runtime, row, spec)
	}()
	writeJSON(w, http.StatusAccepted, toImageJobResource(row))
}

// handleListImageJobs lists a project's one-off image jobs, newest first and without output.
func (rt *Router) handleListImageJobs(w http.ResponseWriter, r *http.Request) {
	js, ok := rt.imageJobs(w)
	if !ok {
		return
	}
	rows, err := js.ListImageJobs(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.internalError(w, "api: list image jobs failed", err, slog.String("project_id", r.PathValue("id")))
		return
	}
	out := make([]imageJobResource, 0, len(rows))
	allowed := len(rows) == 0 || rt.imageJobOutputAllowed(r, r.PathValue("id"))
	for i := range rows {
		res := toImageJobResource(rows[i])
		if !allowed {
			withholdImageJobCommand(&res)
		}
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetImageJob returns one image job with its output. Hiding covers only known
// values, so the output itself needs read_sensitive.
func (rt *Router) handleGetImageJob(w http.ResponseWriter, r *http.Request) {
	row, ok := rt.loadImageJob(w, r)
	if !ok {
		return
	}
	res := toImageJobResource(row)
	if rt.imageJobOutputAllowed(r, row.ProjectID) {
		res.Output, res.OutputStart = row.Output, row.OutputStart
	} else {
		res.OutputWithheld = row.Output != ""
		withholdImageJobCommand(&res)
	}
	writeJSON(w, http.StatusOK, res)
}

func withholdImageJobCommand(res *imageJobResource) {
	if res.Command != "" {
		res.Command, res.CommandWithheld = "", true
	}
}

// imageJobOutputAllowed guards the command and the output. It needs read_sensitive on this project: a caller can hold it through one team and
// be a viewer in the team that owns the job. A failed check withholds the output.
func (rt *Router) imageJobOutputAllowed(r *http.Request, projectID string) bool {
	if !rt.callerHasAbility(r, AbilityReadSensitive) {
		return false
	}
	denied, err := rt.firstDeniedRef(r, AbilityReadSensitive, []resourceRef{projectRef(projectID)})
	if err != nil {
		rt.logger.Error("api: image job output check failed", slog.String("error", err.Error()), slog.String("project_id", projectID))
		return false
	}
	return denied == nil
}

// handleCancelImageJob stops a running image job.
func (rt *Router) handleCancelImageJob(w http.ResponseWriter, r *http.Request) {
	row, ok := rt.loadImageJob(w, r)
	if !ok {
		return
	}
	if row.FinishedAt != "" || !imageJobRuns.cancel(row.ID) {
		writeError(w, http.StatusConflict, "this job is not running")
		return
	}
	rt.auditImageJob(r.Context(), r, auditActionImageJobCancel, row, http.StatusAccepted)
	res := toImageJobResource(row)
	if !rt.imageJobOutputAllowed(r, row.ProjectID) {
		withholdImageJobCommand(&res)
	}
	writeJSON(w, http.StatusAccepted, res)
}

// loadImageJob reads the job through its project, so a job id of another project answers 404.
func (rt *Router) loadImageJob(w http.ResponseWriter, r *http.Request) (store.ImageJob, bool) {
	js, ok := rt.imageJobs(w)
	if !ok {
		return store.ImageJob{}, false
	}
	row, err := js.GetImageJob(r.Context(), r.PathValue("id"), r.PathValue("jobId"))
	if errors.Is(err, store.ErrImageJobNotFound) {
		writeError(w, http.StatusNotFound, "image job not found")
		return store.ImageJob{}, false
	}
	if err != nil {
		rt.internalError(w, "api: load image job failed", err, slog.String("job", r.PathValue("jobId")))
		return store.ImageJob{}, false
	}
	return row, true
}

// reserveImageJob takes a slot while the quota check still holds its lock, so the next check counts this job.
func (rt *Router) reserveImageJob(w http.ResponseWriter, r *http.Request, id string, run *imageJobRun) bool {
	release, ok := rt.admitQuotaEnvOrWrite(w, r, run.projectID, run.envID, store.ResourceOwner{}, quota.Amounts{
		MemoryBytes: run.memoryBytes, NanoCPUs: run.nanoCPUs,
	})
	if !ok {
		return false
	}
	defer release()
	limit := rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyImageJobsMaxConcurrent)
	if !imageJobRuns.reserve(id, run, limit) {
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("this project already runs %d image jobs (setting %s); wait for one to finish or cancel it", limit, runtimesettings.KeyImageJobsMaxConcurrent))
		return false
	}
	return true
}

// imageJobRuntime is the container engine of the control plane server. Other servers may start an
// image from their own cache, which can hold images of other teams.
func (rt *Router) imageJobRuntime(w http.ResponseWriter) (imagejob.Runtime, bool) {
	runtime, err := rt.execRuntimeFor("")
	if err != nil {
		writeError(w, http.StatusNotImplemented, "image jobs need container access, which this control plane does not have")
		return nil, false
	}
	jr, ok := runtime.(imagejob.Runtime)
	if !ok {
		writeError(w, http.StatusNotImplemented, "this container runtime cannot run image jobs")
	}
	return jr, ok
}

func (rt *Router) imageJobServerFull(w http.ResponseWriter, r *http.Request) bool {
	if rt.refuseLowDisk(w, diskguard.OpPull) {
		return true
	}
	if reason := rt.nodeBlockReason(r.Context(), ""); reason != "" {
		writeCodedError(w, http.StatusInsufficientStorage, errCodeNodeCapacity, "this server is out of room ("+reason+"); free space on it and try again")
		return true
	}
	return false
}

// auditImageJob records a lifecycle step. r is nil for a step no caller made. Variables are left out.
func (rt *Router) auditImageJob(ctx context.Context, r *http.Request, action string, row store.ImageJob, status int) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: image job audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: "system", ActorID: "image-job", ActorName: "image job", Ability: AbilityWrite, Method: http.MethodPost,
		Path: "/api/v1/projects/" + row.ProjectID + "/image-jobs/" + row.ID, StatusCode: status, CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: "system", Action: action, Detail: fmt.Sprintf("project=%s job=%s image=%s status=%s command=%s", row.ProjectID, row.ID, row.ImageRef, row.Status, row.Command),
	}
	if r != nil {
		a := rt.accessActor(r)
		entry.ActorType, entry.ActorID, entry.ActorName = a.kind, a.id, a.name
		entry.RemoteAddr, entry.ClientKind = clientIP(r), clientKindFromUserAgent(r.Header.Get("User-Agent"))
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), entry); err != nil {
		rt.logger.Warn("api: image job audit save failed", slog.String("error", err.Error()), slog.String("job", row.ID))
	}
}

func newImageJobID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate image job id: %w", err)
	}
	return imageJobIDPrefix + hex.EncodeToString(buf), nil
}

func (rt *Router) imageJobSeconds(ctx context.Context, key string) time.Duration {
	return time.Duration(rt.runtimeSettings.Int(ctx, key)) * time.Second
}

func imageJobEnv(req createImageJobRequest) map[string]string {
	out := make(map[string]string, len(req.Env)+len(req.Secrets))
	maps.Copy(out, req.Env)
	maps.Copy(out, req.Secrets)
	return out
}

func imageJobEnvNames(req createImageJobRequest) []string {
	return slices.Sorted(maps.Keys(imageJobEnv(req)))
}

// imageJobMask hides every secret, and plain variables whose name says they hold one.
func imageJobMask(req createImageJobRequest) *secretmask.Registry {
	mask := secretmask.New()
	for _, v := range req.Secrets {
		mask.Add(v)
	}
	for k, v := range req.Env {
		if secretArgName.MatchString(k) {
			mask.Add(v)
		}
	}
	return mask
}

// imageJobCommandText masks before it shortens, so a cut never leaves half of a secret.
func imageJobCommandText(argv []string, mask *secretmask.Registry) string {
	masked := make([]string, len(argv))
	for i, a := range argv {
		masked[i] = secretmask.Mask(mask.Mask(a))
	}
	return redactRunArgv(masked)
}

// imageJobRequestError validates and trims the request; "" means it is fine.
func (rt *Router) imageJobRequestError(ctx context.Context, req *createImageJobRequest) string {
	req.Image = strings.TrimSpace(req.Image)
	if req.Image == "" {
		return "image is required"
	}
	if err := validateImageReference(req.Image); err != nil {
		return err.Error()
	}
	if len(req.Command) > 0 && strings.TrimSpace(req.Command[0]) == "" {
		return "the first word of command must name a program"
	}
	for _, a := range req.Command {
		if strings.ContainsRune(a, 0) {
			return "command must not contain a NUL byte"
		}
	}
	if req.MemoryLimitMB < 0 || req.CPULimitMillis < 0 || req.TimeoutSeconds < 0 {
		return "memory_limit_mb, cpu_limit_millis and timeout_seconds must not be negative"
	}
	if msg := rt.bundleEnvRefusal(ctx, req.Env, slices.Sorted(maps.Keys(req.Secrets))); msg != "" {
		return msg
	}
	for _, k := range slices.Sorted(maps.Keys(req.Secrets)) {
		if _, dup := req.Env[k]; dup {
			return fmt.Sprintf("%s is in both env and secrets", k)
		}
		if strings.ContainsRune(req.Secrets[k], 0) {
			return fmt.Sprintf("secret %s must not contain a NUL byte", k)
		}
		if len(req.Secrets[k]) < secretmask.MinLength {
			return fmt.Sprintf("secret %s is shorter than %d characters, so it could not be hidden in the output", k, secretmask.MinLength)
		}
	}
	return ""
}

// imageJobImage resolves the image to the digest its registry has now. It never uses a copy that is
// only on this server.
func (rt *Router) imageJobImage(w http.ResponseWriter, r *http.Request, req createImageJobRequest) (string, *docker.RegistryAuth, bool) {
	if !rt.imageJobRepoAllowed(w, r, req.Image) {
		return "", nil, false
	}
	credID, ok := rt.resolveCreateRegistryCredential(w, r, req.RegistryCredential, "")
	if !ok {
		return "", nil, false
	}
	var auth *docker.RegistryAuth
	if credID != "" {
		var err error
		if auth, err = rt.registryAuthFor(r.Context(), credID, req.Image); err != nil {
			rt.internalError(w, "api: start image job: read registry credential failed", err, slog.String("registry_credential", req.RegistryCredential))
			return "", nil, false
		}
		if auth == nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("registry credential %q is for another registry than this image", req.RegistryCredential))
			return "", nil, false
		}
	}
	if rt.imageResolver == nil {
		writeError(w, http.StatusNotImplemented, "image jobs need registry access, which this control plane does not have")
		return "", nil, false
	}
	ctx, cancel := rt.imageCheckContext(r.Context())
	defer cancel()
	res, err := rt.imageResolver.ResolveImage(ctx, req.Image, auth, true)
	if err != nil || res.Digest == "" {
		if err != nil {
			rt.logger.Warn("api: start image job: resolve failed", slog.String("error", err.Error()), slog.String("image", req.Image))
		}
		writeError(w, http.StatusUnprocessableEntity, "the image could not be read from its registry; check the name and tag, and name a registry credential if it is private")
		return "", nil, false
	}
	return res.Ref, auth, true
}
