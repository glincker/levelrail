package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/scheduledtask"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// A debug copy is a throwaway container of an app version whose start command is replaced
// by a wait, so a shell can be opened when the app itself exits at once. Every route needs
// AbilityRoot plus the app's exec setting, the same two gates as the terminal.

const (
	auditActionDebugCopyStart   = "app.debug_copy.start"
	auditActionDebugCopyAttach  = "app.debug_copy.attach"
	auditActionDebugCopyStop    = "app.debug_copy.stop"
	auditActionDebugCopyExpired = "app.debug_copy.expired"

	// debugCopyQueryParam selects a copy on GET /api/v1/apps/{name}/terminal.
	debugCopyQueryParam    = "debug_copy"
	debugCopyRemoveTimeout = 15 * time.Second
	// debugCopySettle is how long a wait command that cannot run needs to exit.
	debugCopySettle = 500 * time.Millisecond

	debugCopyNoShellMessage = "this image has no usable /bin/sh and sleep, so a shell cannot be opened in it. Add a shell to the image, or build a debug variant of it, and deploy that"
)

// The g keeps the id from reading as the hex suffix of a service container.
var debugCopyIDPattern = lazyre.New(`^dbg[0-9a-f]{12}$`)

// debugCopyBuilder is what *scheduledtask.Runner offers; a runner without it answers 501.
type debugCopyBuilder interface {
	DebugCopyPrefix() string
	DebugCopySpec(ctx context.Context, rt docker.Runtime, req scheduledtask.DebugCopyRequest) (docker.ContainerSpec, error)
}

type debugCopyRequest struct {
	// DeployID picks the version of one deploy; empty uses the app's current image.
	DeployID   string `json:"deploy_id,omitempty"`
	TTLSeconds int    `json:"ttl_seconds,omitempty"`
}

type debugCopyResource struct {
	ID        string    `json:"id"`
	App       string    `json:"app"`
	DeployID  string    `json:"deploy_id,omitempty"`
	Image     string    `json:"image"`
	Running   bool      `json:"running"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	// OriginalCommand is what the app would have run, as argv.
	OriginalCommand []string `json:"original_command"`
}

var debugCopySlots = &oneShotGuard{active: map[string]int{}, cancels: map[string]context.CancelFunc{}}

// debugCopyTarget runs the checks every debug copy route shares and resolves the local runtime.
func (rt *Router) debugCopyTarget(w http.ResponseWriter, r *http.Request) (*store.DesiredService, debugCopyBuilder, docker.Runtime, bool) {
	builder, ok := rt.scheduledTaskRunner.(debugCopyBuilder)
	if !ok || rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "debug copies are not configured on this control plane")
		return nil, nil, nil, false
	}
	svc, ok := rt.loadExecApp(w, r, r.PathValue("name"))
	if !ok || !rt.requireExecAccess(w, svc) {
		return nil, nil, nil, false
	}
	if rt.refuseK8sTargetLocalAction(w, r, svc.Name, "debug") {
		return nil, nil, nil, false
	}
	if !rt.isLocalNode(svc.NodeID) {
		writeError(w, http.StatusConflict, "this app runs on another server; debug copies work only for apps on the control plane server")
		return nil, nil, nil, false
	}
	runtime, err := rt.execRuntime("")
	if err != nil {
		writeError(w, http.StatusBadGateway, "the container runtime is not reachable")
		return nil, nil, nil, false
	}
	return svc, builder, runtime, true
}

// handleCreateDebugCopy starts a short-lived copy
// of an app version that waits instead of running the app, for opening a shell in it.
func (rt *Router) handleCreateDebugCopy(w http.ResponseWriter, r *http.Request) {
	svc, builder, runtime, ok := rt.debugCopyTarget(w, r)
	if !ok {
		return
	}
	var req debugCopyRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.TTLSeconds < 0 {
		writeError(w, http.StatusBadRequest, "ttl_seconds must not be negative")
		return
	}
	// The allowlist is enforced by a helper next to the app's own container, which a copy has not got.
	if svc.Egress != nil {
		writeError(w, http.StatusConflict, "this app has an outbound network policy, which a debug copy cannot enforce, so no copy is started")
		return
	}
	ctx := r.Context()
	version := *svc
	if req.DeployID != "" && !rt.selectDebugDeploy(w, r, &version, req.DeployID) {
		return
	}
	if version.Image == "" || appspec.IsPendingImage(version.Image) {
		writeError(w, http.StatusConflict, "this app has no built image yet")
		return
	}
	if !rt.checkDebugImage(w, r, runtime, &version, version.Image != svc.Image) {
		return
	}

	limit := rt.runtimeSettings.Int(ctx, runtimesettings.KeyDebugCopyMaxPerApp)
	// One create at a time per app: a copy still being created is not in the list yet.
	release, ok := debugCopySlots.acquire(svc.Name, 1)
	if !ok {
		writeError(w, http.StatusConflict, fmt.Sprintf("another debug copy of app %q is being started; try again in a moment", svc.Name))
		return
	}
	defer release()
	existing, err := rt.listDebugCopies(ctx, builder, runtime, svc)
	if err != nil {
		rt.internalError(w, "api: debug copy: list failed", err, slog.String("name", svc.Name))
		return
	}
	if len(existing) >= limit {
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("app %q already has %d debug copies (setting %s); stop one first", svc.Name, limit, runtimesettings.KeyDebugCopyMaxPerApp))
		return
	}

	id, err := newDebugCopyID()
	if err != nil {
		rt.internalError(w, "api: debug copy: generate id failed", err)
		return
	}
	ttl := rt.debugCopyTTL(ctx, req.TTLSeconds)
	now := time.Now().UTC()
	expires := now.Add(time.Duration(ttl) * time.Second)
	spec, err := builder.DebugCopySpec(ctx, runtime, scheduledtask.DebugCopyRequest{
		ID: id, DeployID: req.DeployID, Service: version, TTLSeconds: ttl, ExpiresAt: expires.Unix(),
		Limits: docker.Resources{
			MemoryBytes: int64(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDebugCopyMemoryLimitMB)) << 20,
			NanoCPUs:    int64(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDebugCopyCPULimitMillis)) * 1_000_000,
		},
	})
	if errors.Is(err, scheduledtask.ErrDebugCopyUnavailable) {
		writeError(w, http.StatusNotImplemented, "debug copies are not configured on this control plane")
		return
	}
	if err != nil {
		rt.internalError(w, "api: debug copy: build container failed", err, slog.String("name", svc.Name))
		return
	}
	// Armed before the container exists, so a crash or hang below still ends in a cleanup.
	rt.armDebugCopySweep()
	if !rt.startDebugCopy(w, r, runtime, spec, svc.Name) {
		return
	}
	// Again, because a cleanup pass during the create may have found nothing and stopped.
	rt.armDebugCopySweep()
	rt.auditDebugCopy(r, auditActionDebugCopyStart, svc.Name, id, fmt.Sprintf(" image=%s deploy=%s ttl_seconds=%d", version.Image, req.DeployID, ttl))
	writeJSON(w, http.StatusCreated, debugCopyResource{
		ID: id, App: svc.Name, DeployID: req.DeployID, Image: version.Image, Running: true, CreatedAt: now,
		ExpiresAt: expires.Truncate(time.Second), OriginalCommand: debugOriginalCommand(ctx, runtime, svc, version.Image),
	})
}

// selectDebugDeploy points svc at the image of one of its own finished deploys.
func (rt *Router) selectDebugDeploy(w http.ResponseWriter, r *http.Request, svc *store.DesiredService, deployID string) bool {
	if rt.deployAttempts == nil {
		writeError(w, http.StatusNotImplemented, "deploy history is not available on this control plane")
		return false
	}
	a, err := rt.deployAttempts.GetDeployAttempt(r.Context(), deployID)
	if errors.Is(err, store.ErrDeployAttemptNotFound) || (err == nil && a.ServiceName != svc.Name) {
		writeError(w, http.StatusNotFound, "deploy not found")
		return false
	}
	if err != nil {
		rt.internalError(w, "api: debug copy: load deploy failed", err, slog.String("name", svc.Name))
		return false
	}
	if a.Status != store.DeployAttemptStatusFailed && a.Status != store.DeployAttemptStatusSucceeded {
		writeError(w, http.StatusConflict, "only a deploy that succeeded or failed can be debugged, this one is "+a.Status)
		return false
	}
	gates, ok := rt.deployAttempts.(interface {
		DeployAttemptGateBlocked(ctx context.Context, id string) (bool, error)
	})
	if !ok {
		writeError(w, http.StatusNotImplemented, "deploy gate results are not available on this control plane")
		return false
	}
	blocked, err := gates.DeployAttemptGateBlocked(r.Context(), deployID)
	if err != nil {
		rt.internalError(w, "api: debug copy: load gate result failed", err, slog.String("name", svc.Name))
		return false
	}
	if blocked {
		writeError(w, http.StatusForbidden, "a build check or security scan blocked this version, so it cannot be started")
		return false
	}
	// A rejected or expired approval also ends as a failed deploy; its image must not get the app's secrets.
	if rt.deployApprovals != nil {
		approvals, err := rt.deployApprovals.ListDeployApprovals(r.Context(), "", svc.Name)
		if err != nil {
			rt.internalError(w, "api: debug copy: load approvals failed", err, slog.String("name", svc.Name))
			return false
		}
		for i := range approvals {
			if approvals[i].HeldAttemptID == deployID && approvals[i].Status != store.DeployApprovalStatusApproved {
				writeError(w, http.StatusForbidden, "this deploy was never approved, so its version cannot be started")
				return false
			}
		}
	}
	if a.Image != svc.Image {
		svc.Image, svc.ImageID, svc.ImageIDRef = a.Image, "", ""
	}
	return true
}

// checkDebugImage applies the image signature policy. An older version must still be on this
// server, because pulling its tag again could fetch different content.
func (rt *Router) checkDebugImage(w http.ResponseWriter, r *http.Request, runtime docker.Runtime, svc *store.DesiredService, older bool) bool {
	if insp, ok := runtime.(interface {
		InspectImageID(ctx context.Context, ref string) (string, error)
	}); ok && older {
		id, err := insp.InspectImageID(r.Context(), svc.Image)
		if err != nil {
			rt.internalError(w, "api: debug copy: inspect image failed", err, slog.String("name", svc.Name))
			return false
		}
		if id == "" {
			writeError(w, http.StatusConflict, "the image of this deploy is not on the server: the build did not finish, or the image was cleaned up")
			return false
		}
		svc.ImageID, svc.ImageIDRef = id, svc.Image
	}
	return !rt.refuseUnsignedService(r.Context(), w, *svc)
}

// startDebugCopy creates and starts the container, and removes it again on every failure.
func (rt *Router) startDebugCopy(w http.ResponseWriter, r *http.Request, runtime docker.Runtime, spec docker.ContainerSpec, app string) bool {
	id, err := runtime.Create(r.Context(), spec)
	if err != nil {
		rt.logger.Error("api: debug copy: create failed", slog.String("error", err.Error()), slog.String("name", app))
		writeError(w, http.StatusBadGateway, "the debug copy could not be created; check that the image can be pulled on this server")
		return false
	}
	fail := func(status int, msg string) bool {
		rt.removeDebugCopy(r.Context(), runtime, id)
		writeError(w, status, msg)
		return false
	}
	if err := runtime.Start(r.Context(), id); err != nil {
		if missingShellError(err) {
			return fail(http.StatusUnprocessableEntity, debugCopyNoShellMessage)
		}
		rt.logger.Error("api: debug copy: start failed", slog.String("error", err.Error()), slog.String("name", app))
		return fail(http.StatusBadGateway, "the debug copy could not be started")
	}
	select {
	case <-r.Context().Done():
		return fail(http.StatusRequestTimeout, "request canceled")
	case <-time.After(debugCopySettle):
	}
	state, err := runtime.InspectByName(r.Context(), spec.Name)
	if err != nil {
		rt.logger.Error("api: debug copy: inspect failed", slog.String("error", err.Error()), slog.String("name", app))
		return fail(http.StatusBadGateway, "the debug copy could not be checked after its start")
	}
	if state == nil || !state.Running {
		return fail(http.StatusUnprocessableEntity, debugCopyNoShellMessage)
	}
	return true
}

func missingShellError(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "/bin/sh") &&
		(strings.Contains(msg, "no such file or directory") || strings.Contains(msg, "executable file not found"))
}

func (rt *Router) removeDebugCopy(ctx context.Context, runtime docker.Runtime, containerID string) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), debugCopyRemoveTimeout)
	defer cancel()
	remove := runtime.Remove
	// An image that declares a VOLUME gets an anonymous one, which must not outlive the copy.
	if v, ok := runtime.(docker.AnonVolumeRemover); ok {
		remove = v.RemoveWithVolumes
	}
	if err := remove(ctx, containerID, true); err != nil {
		rt.logger.Warn("api: debug copy: remove failed, the cleanup retries", slog.String("container", containerID), slog.String("error", err.Error()))
		return false
	}
	return true
}

// handleListDebugCopies lists the debug copies of an app that still exist, with their time limit
// and the app's original start command.
func (rt *Router) handleListDebugCopies(w http.ResponseWriter, r *http.Request) {
	svc, builder, runtime, ok := rt.debugCopyTarget(w, r)
	if !ok {
		return
	}
	copies, err := rt.listDebugCopies(r.Context(), builder, runtime, svc)
	if err != nil {
		rt.internalError(w, "api: debug copy: list failed", err, slog.String("name", svc.Name))
		return
	}
	out := make([]debugCopyResource, 0, len(copies))
	for i := range copies {
		c := &copies[i]
		out = append(out, debugCopyResource{
			ID: c.Labels[scheduledtask.DebugCopyIDLabel], App: svc.Name, DeployID: c.Labels[scheduledtask.DebugCopyDeployLabel],
			Image: c.Image, Running: c.Running, CreatedAt: c.Created, ExpiresAt: debugCopyExpiry(c.Labels),
			OriginalCommand: debugOriginalCommand(r.Context(), runtime, svc, c.Image),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleDeleteDebugCopy removes a debug copy, which also ends every terminal opened in it.
func (rt *Router) handleDeleteDebugCopy(w http.ResponseWriter, r *http.Request) {
	svc, builder, runtime, ok := rt.debugCopyTarget(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	state, ok := rt.findDebugCopy(w, r, builder, runtime, svc, id)
	if !ok {
		return
	}
	if !rt.removeDebugCopy(r.Context(), runtime, state.ID) {
		writeError(w, http.StatusBadGateway, "the debug copy could not be removed; it is removed when it expires")
		return
	}
	rt.auditDebugCopy(r, auditActionDebugCopyStop, svc.Name, id, "")
	w.WriteHeader(http.StatusNoContent)
}

// resolveDebugCopyTerminal finds the copy a terminal asked for.
func (rt *Router) resolveDebugCopyTerminal(w http.ResponseWriter, r *http.Request, id string) (docker.Runtime, *docker.ContainerState, bool) {
	svc, builder, runtime, ok := rt.debugCopyTarget(w, r)
	if !ok {
		return nil, nil, false
	}
	state, ok := rt.findDebugCopy(w, r, builder, runtime, svc, id)
	if !ok {
		return nil, nil, false
	}
	if !state.Running || !time.Now().Before(debugCopyExpiry(state.Labels)) {
		writeError(w, http.StatusConflict, "this debug copy has ended, start a new one")
		return nil, nil, false
	}
	// The cleanup may not have run yet since the app's settings changed.
	if reason := rt.debugCopyEndReason(r.Context(), svc.Name, svc.Incarnation, false); reason != "" {
		writeError(w, http.StatusConflict, "this debug copy is being removed: "+reason)
		return nil, nil, false
	}
	rt.auditDebugCopy(r, auditActionDebugCopyAttach, svc.Name, id, "")
	return runtime, state, true
}

func (rt *Router) findDebugCopy(w http.ResponseWriter, r *http.Request, builder debugCopyBuilder, runtime docker.Runtime, svc *store.DesiredService, id string) (*docker.ContainerState, bool) {
	if debugCopyIDPattern.MatchString(id) {
		copies, err := rt.listDebugCopies(r.Context(), builder, runtime, svc)
		if err != nil {
			rt.internalError(w, "api: debug copy: list failed", err, slog.String("name", svc.Name))
			return nil, false
		}
		for i := range copies {
			if copies[i].Labels[scheduledtask.DebugCopyIDLabel] == id {
				return &copies[i], true
			}
		}
	}
	writeError(w, http.StatusNotFound, "debug copy not found")
	return nil, false
}

// listDebugCopies returns the copies of svc, leaving out those of an earlier app with the same name.
func (rt *Router) listDebugCopies(ctx context.Context, builder debugCopyBuilder, runtime docker.Runtime, svc *store.DesiredService) ([]docker.ContainerState, error) {
	all, err := rt.allDebugCopies(ctx, builder, runtime)
	if err != nil {
		return nil, err
	}
	out := make([]docker.ContainerState, 0, len(all))
	for i := range all {
		if all[i].Labels[scheduledtask.RehearsalLabel] != "" {
			continue
		}
		if all[i].Labels[scheduledtask.DebugCopyAppLabel] == svc.Name && all[i].Labels[appspec.IncarnationLabelKey] == svc.Incarnation {
			out = append(out, all[i])
		}
	}
	return out, nil
}

// allDebugCopies trusts only the reserved labels, which no app can set, and this instance's own containers.
func (rt *Router) allDebugCopies(ctx context.Context, builder debugCopyBuilder, runtime docker.Runtime) ([]docker.ContainerState, error) {
	ctx, cancel := context.WithTimeout(ctx, debugCopyRemoveTimeout)
	defer cancel()
	found, err := runtime.ListByPrefix(ctx, builder.DebugCopyPrefix())
	if err != nil {
		return nil, fmt.Errorf("list debug copies: %w", err)
	}
	instance, err := rt.debugCopyInstance(ctx)
	if err != nil {
		return nil, err
	}
	out := found[:0:0]
	for i := range found {
		label := found[i].Labels[appspec.InstanceLabelKey]
		if !debugCopyIDPattern.MatchString(found[i].Labels[scheduledtask.DebugCopyIDLabel]) || (label != "" && instance != "" && label != instance) {
			continue
		}
		out = append(out, found[i])
	}
	return out, nil
}

// debugCopyInstance is this control plane's id, empty when the store has none.
func (rt *Router) debugCopyInstance(ctx context.Context) (string, error) {
	src, ok := rt.appGroups.(interface {
		GetOrCreateInstanceID(ctx context.Context) (string, error)
	})
	if !ok {
		return "", nil
	}
	id, err := src.GetOrCreateInstanceID(ctx)
	if err != nil {
		return "", fmt.Errorf("list debug copies: instance id: %w", err)
	}
	return id, nil
}

// debugCopyExpiry reads the time limit; an unreadable one counts as already over.
func debugCopyExpiry(labels map[string]string) time.Time {
	n, err := strconv.ParseInt(labels[scheduledtask.DebugCopyExpiresLabel], 10, 64)
	if err != nil {
		return time.Unix(0, 0).UTC()
	}
	return time.Unix(n, 0).UTC()
}

func (rt *Router) debugCopyTTL(ctx context.Context, requested int) int {
	if requested <= 0 {
		requested = rt.runtimeSettings.Int(ctx, runtimesettings.KeyDebugCopyDefaultTTLSeconds)
	}
	return min(requested, rt.runtimeSettings.Int(ctx, runtimesettings.KeyDebugCopyMaxTTLSeconds))
}

// debugOriginalCommand is the argv the app starts with. As in Docker, an entrypoint set on the
// app also drops the image's own command.
func debugOriginalCommand(ctx context.Context, runtime docker.Runtime, svc *store.DesiredService, image string) []string {
	entrypoint, command := svc.Entrypoint, svc.Command
	if insp, ok := runtime.(docker.ImageDetailInspector); ok && len(entrypoint) == 0 {
		if d, err := insp.InspectImageDetails(ctx, image); err == nil && d != nil {
			entrypoint = d.Entrypoint
			if len(command) == 0 {
				command = d.Cmd
			}
		}
	}
	// A lone "" clears the entrypoint, it is not a program.
	if len(entrypoint) == 1 && entrypoint[0] == "" {
		entrypoint = nil
	}
	return append(append([]string{}, entrypoint...), command...)
}

func newDebugCopyID() (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate debug copy id: %w", err)
	}
	return "dbg" + hex.EncodeToString(buf), nil
}

// auditDebugCopy adds the app, copy and version to the audit log, on top of the row every
// root route writes. Env values and the start command are never part of it.
func (rt *Router) auditDebugCopy(r *http.Request, action, app, copyID, detail string) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: debug copy audit id failed", slog.String("error", err.Error()))
		return
	}
	a := rt.accessActor(r)
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRoot, Method: r.Method, Path: "/api/v1/apps/" + app + "/debug-copies/" + copyID, StatusCode: http.StatusOK,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: action, Detail: "app=" + app + " copy=" + copyID + detail,
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: debug copy audit save failed", slog.String("error", err.Error()), slog.String("app", app))
	}
}
