package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

// Audit actions for admin device grants.
const (
	auditActionDeviceGranted = "app.device_granted"
	auditActionDeviceRevoked = "app.device_revoked"
)

const (
	msgDeviceAdminOnly  = "only an instance admin signed in as themselves can grant or revoke a device"
	msgDeviceRemoteNode = "device access works only for apps that run entirely on this server"
)

type deviceGrantStore interface {
	ListDeviceGrants(ctx context.Context, app string) ([]store.DeviceGrant, error)
	AddDeviceGrant(ctx context.Context, g store.DeviceGrant) (bool, error)
	RevokeDeviceGrant(ctx context.Context, app, path string) (bool, error)
}

type appDeviceResource struct {
	Path      string `json:"path"`
	Class     string `json:"class"`
	GrantedBy string `json:"granted_by"`
	CreatedAt string `json:"created_at"`
	// Active is false when the app no longer runs on the node the grant was made for.
	Active bool `json:"active"`
	// Reason says why a granted device is not being applied.
	Reason string `json:"reason,omitempty"`
	// StillAttached is a revoked device a container has not given up yet.
	StillAttached bool `json:"still_attached,omitempty"`
}

type appDevicesResource struct {
	App     string              `json:"app"`
	Devices []appDeviceResource `json:"devices"`
	// Supported is false when the app runs on another node.
	Supported bool `json:"supported"`
}

type grantAppDeviceRequest struct {
	Path string `json:"path"`
}

// loadDeviceApp writes the failure itself, so callers only see apps that exist.
func (rt *Router) loadDeviceApp(w http.ResponseWriter, r *http.Request) (*store.DesiredService, deviceGrantStore, bool) {
	// ref: 808524f5e9c8
	name := r.PathValue("name")
	st, ok := rt.apps.(deviceGrantStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "device access is not available")
		return nil, nil, false
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		rt.writeAppNotFound(r.Context(), w, name)
		return nil, nil, false
	} else if err != nil {
		rt.internalError(w, "api: devices: load app", err, slog.String("name", name))
		return nil, nil, false
	}
	return svc, st, true
}

func (rt *Router) deviceSupported(svc *store.DesiredService) bool {
	return application.SameNode(svc.NodeID, "", rt.localNodeID) && len(svc.ReplicaNodes) == 0
}

// deviceGrantAllowed is stricter than the route's ability check: a resource allow policy,
// a team role, an agent token or an AI chat turn never reaches a host device.
func (rt *Router) deviceGrantAllowed(r *http.Request) (bool, error) {
	kind, id, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		return false, err
	}
	if !hasAbility(abilities, AbilityRoot) {
		return false, nil
	}
	scope, err := rt.principalTeamScope(r.Context(), kind, id)
	if err != nil {
		return false, err
	}
	if scope != nil && !scope.instance {
		return false, nil
	}
	if kind != store.PrincipalTypeToken {
		return true, nil
	}
	rec, err := rt.tokens.GetAPITokenByID(r.Context(), id)
	if err != nil {
		return false, err
	}
	if err := rt.bindAgent(r.Context(), rec); err != nil {
		return false, err
	}
	return rec.AgentID == "" && rec.AgentName == "" && rt.aiTurns.get(rec.ID) == nil, nil
}

func (rt *Router) requireDeviceAdmin(w http.ResponseWriter, r *http.Request) bool {
	ok, err := rt.deviceGrantAllowed(r)
	if err != nil {
		rt.internalError(w, "api: devices: check caller", err)
		return false
	}
	if !ok {
		writeError(w, http.StatusForbidden, msgDeviceAdminOnly)
	}
	return ok
}

func (rt *Router) writeAppDevices(w http.ResponseWriter, r *http.Request, svc *store.DesiredService, st deviceGrantStore) {
	grants, err := st.ListDeviceGrants(r.Context(), svc.Name)
	if err != nil {
		rt.internalError(w, "api: list devices", err, slog.String("name", svc.Name))
		return
	}
	out := appDevicesResource{App: svc.Name, Devices: []appDeviceResource{}, Supported: rt.deviceSupported(svc)}
	view := rt.hostDevices()
	granted := map[string]bool{}
	for _, g := range grants {
		item := appDeviceResource{
			Path: g.Path, Class: dockerguard.AppDeviceClass(g.Path), GrantedBy: g.GrantedBy, CreatedAt: g.CreatedAt,
			Active: out.Supported && application.SameNode(g.NodeID, svc.NodeID, rt.localNodeID),
		}
		if item.Active {
			if _, err := view.Resolve(g.Path); err != nil {
				item.Active, item.Reason = false, err.Error()
			}
		}
		granted[g.Path] = true
		out.Devices = append(out.Devices, item)
	}
	lingering, err := rt.revokedDevicesAttached(r.Context(), svc, granted)
	if err != nil {
		rt.internalError(w, "api: list attached devices", err, slog.String("name", svc.Name))
		return
	}
	for _, p := range lingering {
		out.Devices = append(out.Devices, appDeviceResource{Path: p, Class: dockerguard.AppDeviceClass(p), StillAttached: true})
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) hostDevices() dockerguard.DeviceFS {
	if rt.deviceFS != nil {
		return *rt.deviceFS
	}
	return dockerguard.HostDeviceFS()
}

// revokedDevicesAttached lists devices local containers still map that nothing grants now.
func (rt *Router) revokedDevicesAttached(ctx context.Context, svc *store.DesiredService, granted map[string]bool) ([]string, error) {
	if rt.execRuntime == nil {
		return nil, nil
	}
	local, err := rt.execRuntime("")
	if err != nil {
		return nil, fmt.Errorf("resolve local runtime: %w", err)
	}
	containers, err := local.ListByPrefix(ctx, svc.Name)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	mapped, err := application.MappedAdminDevices(ctx, local, svc.Name, containers)
	if err != nil {
		return nil, err
	}
	template := application.TemplateDevicePaths(svc.GrantedCaps)
	var out []string
	for _, devices := range mapped {
		for _, d := range devices {
			if !granted[d] && !slices.Contains(template, d) {
				out = append(out, d)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// handleListAppDevices returns the host devices granted to the app.
//
// GET /api/v1/apps/{name}/devices
func (rt *Router) handleListAppDevices(w http.ResponseWriter, r *http.Request) {
	svc, st, ok := rt.loadDeviceApp(w, r)
	if ok {
		rt.writeAppDevices(w, r, svc, st)
	}
}

// handleGrantAppDevice gives the app one serial, video or GPU render device; instance admins only.
//
// PUT /api/v1/apps/{name}/devices
func (rt *Router) handleGrantAppDevice(w http.ResponseWriter, r *http.Request) {
	if !rt.requireDeviceAdmin(w, r) {
		return
	}
	svc, st, ok := rt.loadDeviceApp(w, r)
	if !ok {
		return
	}
	var req grantAppDeviceRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !rt.deviceSupported(svc) {
		writeError(w, http.StatusConflict, msgDeviceRemoteNode)
		return
	}
	if _, err := rt.hostDevices().Resolve(req.Path); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	actor := rt.accessActor(r)
	added, err := st.AddDeviceGrant(r.Context(), store.DeviceGrant{App: svc.Name, NodeID: svc.NodeID, Path: req.Path, GrantedBy: actor.name})
	if err != nil {
		rt.internalError(w, "api: grant device", err, slog.String("name", svc.Name))
		return
	}
	if added {
		rt.auditDevice(r, actor, auditActionDeviceGranted, svc, req.Path)
		rt.nudgeReconciler()
	}
	rt.writeAppDevices(w, r, svc, st)
}

// handleRevokeAppDevice takes a device away; the app is recreated without it.
//
// DELETE /api/v1/apps/{name}/devices?path=/dev/ttyUSB0
func (rt *Router) handleRevokeAppDevice(w http.ResponseWriter, r *http.Request) {
	if !rt.requireDeviceAdmin(w, r) {
		return
	}
	svc, st, ok := rt.loadDeviceApp(w, r)
	if !ok {
		return
	}
	path := r.URL.Query().Get("path")
	if path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	removed, err := st.RevokeDeviceGrant(r.Context(), svc.Name, path)
	if err != nil {
		rt.internalError(w, "api: revoke device", err, slog.String("name", svc.Name))
		return
	}
	if removed {
		rt.auditDevice(r, rt.accessActor(r), auditActionDeviceRevoked, svc, path)
		rt.nudgeReconciler()
	}
	rt.writeAppDevices(w, r, svc, st)
}

func (rt *Router) auditDevice(r *http.Request, a accessActor, action string, svc *store.DesiredService, path string) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: device audit id failed", slog.String("error", err.Error()))
		return
	}
	detail, _ := json.Marshal(map[string]string{"app": svc.Name, "node": svc.NodeID, "device": path})
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRoot, Method: r.Method, Path: r.URL.Path, StatusCode: http.StatusOK,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.UserAgent()), Action: action, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: save device audit failed", slog.String("action", action), slog.String("error", err.Error()))
	}
}
