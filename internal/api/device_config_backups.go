package api

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deviceconfig"
	"github.com/glincker/levelrail/internal/store"
)

const (
	defaultDeviceConfigHours  = 24
	defaultDeviceConfigRetain = 30
)

// WithDeviceConfigBackups enables router and switch configuration backups.
func WithDeviceConfigBackups(svc *deviceconfig.Service) Option {
	// ref: 1e33d5f2e039
	return func(rt *Router) { rt.deviceConfigs = svc }
}

type deviceConfigSourceResource struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Address       string `json:"address"`
	Username      string `json:"username"`
	Fingerprint   string `json:"fingerprint,omitempty"`
	IntervalHours int    `json:"interval_hours"`
	Retain        int    `json:"retain"`
	LastRunAt     string `json:"last_run_at,omitempty"`
	LastError     string `json:"last_error,omitempty"`
	LastChangeAt  string `json:"last_change_at,omitempty"`
	ChangeUnread  bool   `json:"change_unread"`
}

type deviceConfigVersionResource struct {
	ID        string `json:"id"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
	CreatedAt string `json:"created_at"`
}

type deviceConfigRequest struct {
	Name          string `json:"name"`
	Kind          string `json:"kind,omitempty"`
	Address       string `json:"address"`
	Username      string `json:"username"`
	Credential    string `json:"credential,omitempty"`
	Fingerprint   string `json:"fingerprint,omitempty"`
	IntervalHours *int   `json:"interval_hours,omitempty"`
	Retain        *int   `json:"retain,omitempty"`
}

type deviceConfigDelete struct {
	Confirm string `json:"confirm"`
}

type deviceConfigRunResult struct {
	Changed bool `json:"changed"`
}

func toDeviceConfigSource(s store.DeviceConfigSource) deviceConfigSourceResource {
	return deviceConfigSourceResource{
		ID: s.ID, Name: s.Name, Kind: s.Kind, Address: s.Address, Username: s.Username, Fingerprint: s.Fingerprint,
		IntervalHours: s.IntervalHours, Retain: s.Retain, LastRunAt: s.LastRunAt, LastError: s.LastError,
		LastChangeAt: s.LastChangeAt, ChangeUnread: s.ChangeUnread,
	}
}

func (rt *Router) deviceConfigsReady(w http.ResponseWriter) bool {
	if rt.deviceConfigs == nil {
		writeError(w, http.StatusNotImplemented, "device config backups are not configured on this control plane (no master key set)")
		return false
	}
	return true
}

func (rt *Router) deviceConfigSource(w http.ResponseWriter, r *http.Request) (store.DeviceConfigSource, bool) {
	if !rt.deviceConfigsReady(w) {
		return store.DeviceConfigSource{}, false
	}
	s, err := rt.deviceConfigs.Store.GetDeviceConfigSource(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrDeviceConfigNotFound) {
		writeError(w, http.StatusNotFound, "device config source not found")
		return s, false
	}
	if err != nil {
		rt.internalError(w, "api: load device config source failed", err)
		return s, false
	}
	return s, true
}

// applyDeviceConfig validates req onto base.
func applyDeviceConfig(base store.DeviceConfigSource, req deviceConfigRequest) (store.DeviceConfigSource, error) {
	base.Name, base.Address, base.Username = strings.TrimSpace(req.Name), strings.TrimSpace(req.Address), strings.TrimSpace(req.Username)
	base.Fingerprint = strings.TrimSpace(req.Fingerprint)
	if req.IntervalHours != nil {
		base.IntervalHours = *req.IntervalHours
	}
	if req.Retain != nil {
		base.Retain = *req.Retain
	}
	if base.Name == "" || base.Username == "" {
		return base, errors.New("name and username are required")
	}
	host := base.Address
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host == "" || strings.ContainsAny(base.Address, "/@?# \t\r\n") {
		return base, errors.New("address must be a host or host:port")
	}
	if base.IntervalHours < 0 || base.IntervalHours > 24*31 || base.Retain < 1 || base.Retain > 1000 {
		return base, errors.New("interval_hours must be 0 to 744 (0 is manual) and retain 1 to 1000")
	}
	return base, nil
}

func (rt *Router) handleListDeviceConfigs(w http.ResponseWriter, r *http.Request) {
	if !rt.deviceConfigsReady(w) {
		return
	}
	sources, err := rt.deviceConfigs.Store.ListDeviceConfigSources(r.Context())
	if err != nil {
		rt.internalError(w, "api: list device config sources failed", err)
		return
	}
	out := make([]deviceConfigSourceResource, 0, len(sources))
	// The login name and device errors are for root only.
	root := rt.callerHasAbility(r, AbilityRoot)
	for _, s := range sources {
		res := toDeviceConfigSource(s)
		if !root {
			res.Username, res.LastError = "", ""
		}
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCreateDeviceConfig adds a router or switch config source.
func (rt *Router) handleCreateDeviceConfig(w http.ResponseWriter, r *http.Request) {
	if !rt.deviceConfigsReady(w) {
		return
	}
	var req deviceConfigRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if !slices.Contains(deviceconfig.Kinds, req.Kind) {
		writeError(w, http.StatusBadRequest, "kind must be opnsense, mikrotik or openwrt")
		return
	}
	src, err := applyDeviceConfig(store.DeviceConfigSource{
		Kind: req.Kind, IntervalHours: defaultDeviceConfigHours, Retain: defaultDeviceConfigRetain,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}, req)
	if err == nil && req.Credential == "" {
		err = errors.New("credential is required")
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if src.ID, err = deviceconfig.NewID("dcs_"); err != nil {
		rt.internalError(w, "api: create device config: id failed", err)
		return
	}
	err = rt.deviceConfigs.Create(r.Context(), src, req.Credential)
	if errors.Is(err, store.ErrDeviceConfigExists) {
		writeError(w, http.StatusConflict, "a source with this name exists")
		return
	}
	if err != nil {
		rt.internalError(w, "api: create device config failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, toDeviceConfigSource(src))
}

// handleUpdateDeviceConfig changes a device config source.
func (rt *Router) handleUpdateDeviceConfig(w http.ResponseWriter, r *http.Request) {
	cur, ok := rt.deviceConfigSource(w, r)
	if !ok {
		return
	}
	var req deviceConfigRequest
	if !decodeReq(w, r, &req) {
		return
	}
	next, err := applyDeviceConfig(cur, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// The stored password must not follow the source to a different host.
	if next.Address != cur.Address && req.Credential == "" {
		writeError(w, http.StatusBadRequest, "changing the address requires the credential again")
		return
	}
	err = rt.deviceConfigs.Update(r.Context(), next, req.Credential)
	if errors.Is(err, store.ErrDeviceConfigExists) {
		writeError(w, http.StatusConflict, "a source with this name exists")
		return
	}
	if err != nil {
		rt.internalError(w, "api: update device config failed", err)
		return
	}
	writeJSON(w, http.StatusOK, toDeviceConfigSource(next))
}

// handleDeleteDeviceConfig removes a device config source and its versions.
func (rt *Router) handleDeleteDeviceConfig(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.deviceConfigSource(w, r)
	if !ok {
		return
	}
	var req deviceConfigDelete
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Confirm != s.Name {
		writeError(w, http.StatusBadRequest, "confirm must be the source name: deleting removes every stored version")
		return
	}
	if err := rt.deviceConfigs.Delete(r.Context(), s.ID); err != nil {
		rt.internalError(w, "api: delete device config failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleRunDeviceConfig backs up a device config now.
func (rt *Router) handleRunDeviceConfig(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.deviceConfigSource(w, r)
	if !ok {
		return
	}
	changed, err := rt.deviceConfigs.Run(context.WithoutCancel(r.Context()), s.ID)
	if errors.Is(err, deviceconfig.ErrBusy) {
		writeError(w, http.StatusConflict, "an export of this device is already running")
		return
	}
	if err != nil {
		rt.logger.Warn("api: device config export failed", slog.String("source", s.ID), slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, strings.TrimPrefix(err.Error(), "deviceconfig: "))
		return
	}
	writeJSON(w, http.StatusOK, deviceConfigRunResult{Changed: changed})
}

// handleAckDeviceConfig marks a device config change as reviewed.
func (rt *Router) handleAckDeviceConfig(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.deviceConfigSource(w, r)
	if !ok {
		return
	}
	if err := rt.deviceConfigs.Store.AckDeviceConfigChange(r.Context(), s.ID); err != nil {
		rt.internalError(w, "api: acknowledge device config change failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (rt *Router) deviceConfigVersions(w http.ResponseWriter, r *http.Request) (store.DeviceConfigSource, []store.DeviceConfigVersion, bool) {
	s, ok := rt.deviceConfigSource(w, r)
	if !ok {
		return s, nil, false
	}
	versions, err := rt.deviceConfigs.Store.ListDeviceConfigVersions(r.Context(), s.ID)
	if err != nil {
		rt.internalError(w, "api: list device config versions failed", err)
		return s, nil, false
	}
	return s, versions, true
}

// handleListDeviceConfigVersions lists stored versions of a device config.
func (rt *Router) handleListDeviceConfigVersions(w http.ResponseWriter, r *http.Request) {
	_, versions, ok := rt.deviceConfigVersions(w, r)
	if !ok {
		return
	}
	out := make([]deviceConfigVersionResource, 0, len(versions))
	for _, v := range versions {
		out = append(out, deviceConfigVersionResource{ID: v.ID, SHA256: v.SHA256, SizeBytes: v.SizeBytes, CreatedAt: v.CreatedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleDownloadDeviceConfigVersion serves the export; it holds device passwords, so it is root only.
func (rt *Router) handleDownloadDeviceConfigVersion(w http.ResponseWriter, r *http.Request) {
	s, versions, ok := rt.deviceConfigVersions(w, r)
	if !ok {
		return
	}
	id := r.PathValue("version")
	if !slices.ContainsFunc(versions, func(v store.DeviceConfigVersion) bool { return v.ID == id }) {
		writeError(w, http.StatusNotFound, "version not found")
		return
	}
	data, err := rt.deviceConfigs.Content(r.Context(), s.ID, id)
	if err != nil {
		rt.internalError(w, "api: read device config version failed", err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+s.ID+"-"+id+`.conf"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// handleDiffDeviceConfigVersion compares a version with the one before it.
func (rt *Router) handleDiffDeviceConfigVersion(w http.ResponseWriter, r *http.Request) {
	s, versions, ok := rt.deviceConfigVersions(w, r)
	if !ok {
		return
	}
	id := r.PathValue("version")
	i := slices.IndexFunc(versions, func(v store.DeviceConfigVersion) bool { return v.ID == id })
	if i < 0 {
		writeError(w, http.StatusNotFound, "version not found")
		return
	}
	var before []byte
	if i+1 < len(versions) {
		data, err := rt.deviceConfigs.Content(r.Context(), s.ID, versions[i+1].ID)
		if err != nil {
			rt.internalError(w, "api: read device config version failed", err)
			return
		}
		before = data
	}
	after, err := rt.deviceConfigs.Content(r.Context(), s.ID, id)
	if err != nil {
		rt.internalError(w, "api: read device config version failed", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, deviceconfig.Diff(string(before), string(after)))
}
