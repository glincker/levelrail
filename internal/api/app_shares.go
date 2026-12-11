package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/sharemount"
	"github.com/glincker/levelrail/internal/store"
)

// Data directories of common databases: a network share under one risks corruption.
var databaseDataDirs = []string{"/var/lib/postgresql", "/var/lib/mysql", "/var/lib/mariadb", "/data/db", "/var/lib/mongodb", "/var/lib/clickhouse"}

type appShareRequest struct {
	Name string `json:"name"`
	// Share is a registered network share's name or id.
	Share         string `json:"share"`
	ContainerPath string `json:"container_path"`
	Subpath       string `json:"subpath,omitempty"`
	ReadOnly      bool   `json:"read_only,omitempty"`
}

type setAppSharesRequest struct {
	Mounts []appShareRequest `json:"mounts"`
	// Force allows a mount under a database data directory.
	Force bool `json:"force,omitempty"`
}

type appShareResource struct {
	Name          string `json:"name"`
	Share         string `json:"share"`
	ShareID       string `json:"share_id"`
	ContainerPath string `json:"container_path"`
	Subpath       string `json:"subpath,omitempty"`
	ReadOnly      bool   `json:"read_only"`
	// Status is pending, ready or error.
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
	CheckedAt string `json:"checked_at,omitempty"`
}

type appSharesResponse struct {
	Name   string             `json:"name"`
	Mounts []appShareResource `json:"mounts"`
}

func (rt *Router) loadShareApp(w http.ResponseWriter, r *http.Request, name string) (*store.DesiredService, bool) {
	// ref: d65ddcd46bae
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: app shares: load app failed", err, slog.String("name", name))
		return nil, false
	}
	return svc, true
}

func (rt *Router) writeAppShares(w http.ResponseWriter, r *http.Request, name string) {
	mounts, err := rt.networkShares.ListAppShareMounts(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: list app shares failed", err, slog.String("name", name))
		return
	}
	shares, err := rt.networkShares.ListNetworkShares(r.Context())
	if err != nil {
		rt.internalError(w, "api: list app shares: list shares failed", err, slog.String("name", name))
		return
	}
	names := make(map[string]string, len(shares))
	for _, s := range shares {
		names[s.ID] = s.Name
	}
	out := make([]appShareResource, 0, len(mounts))
	for _, m := range mounts {
		out = append(out, appShareResource{
			Name: m.Name, Share: names[m.ShareID], ShareID: m.ShareID, ContainerPath: m.ContainerPath,
			Subpath: m.Subpath, ReadOnly: m.ReadOnly, Status: m.LastStatus, Error: m.LastError, CheckedAt: m.LastCheckedAt,
		})
	}
	writeJSON(w, http.StatusOK, appSharesResponse{Name: name, Mounts: out})
}

// handleListAppShares handles GET /api/v1/apps/{name}/shares.
func (rt *Router) handleListAppShares(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, ok := rt.loadShareApp(w, r, name); !ok {
		return
	}
	rt.writeAppShares(w, r, name)
}

// handleSetAppShares handles PUT /api/v1/apps/{name}/shares, a full replace
// that applies at the next deploy or restart, like volumes. AbilityWriteSensitive
// because shares are instance-wide and carry stored credentials.
func (rt *Router) handleSetAppShares(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req setAppSharesRequest
	if !decodeReq(w, r, &req) {
		return
	}
	svc, ok := rt.loadShareApp(w, r, name)
	if !ok {
		return
	}
	shares, err := rt.networkShares.ListNetworkShares(r.Context())
	if err != nil {
		rt.internalError(w, "api: set app shares: list shares failed", err, slog.String("name", name))
		return
	}
	mounts, msg := resolveAppShares(svc, shares, req)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if err := rt.networkShares.SetAppShareMounts(r.Context(), name, mounts); err != nil {
		rt.internalError(w, "api: set app shares failed", err, slog.String("name", name))
		return
	}
	rt.nudgeReconciler()
	rt.writeAppShares(w, r, name)
}

// resolveAppShares validates req against the app's other mounts; a non-empty msg is a 400.
func resolveAppShares(svc *store.DesiredService, shares []store.NetworkShare, req setAppSharesRequest) (mounts []store.AppShareMount, msg string) {
	used := map[string]bool{}
	for _, v := range svc.Volumes {
		used[v.ContainerPath] = true
	}
	for _, m := range svc.BindMounts {
		used[m.ContainerPath] = true
	}
	names := map[string]bool{}
	for _, in := range req.Mounts {
		if !volumeNameRe.MatchString(in.Name) || names[in.Name] {
			return nil, fmt.Sprintf("share mount name %q must be unique, lowercase alphanumeric and hyphens, starting with a letter", in.Name)
		}
		names[in.Name] = true
		i := slices.IndexFunc(shares, func(s store.NetworkShare) bool { return s.ID == in.Share || s.Name == in.Share })
		if i < 0 {
			return nil, fmt.Sprintf("mount %q: no network share named %q", in.Name, in.Share)
		}
		target := in.ContainerPath
		if !path.IsAbs(target) || path.Clean(target) != target || target == "/" || strings.ContainsAny(target, ":,\n") {
			return nil, fmt.Sprintf("mount %q: %q must be a clean absolute path other than /", in.Name, target)
		}
		if used[target] {
			return nil, fmt.Sprintf("mount path %q is already used by another mount", target)
		}
		used[target] = true
		if !req.Force && slices.ContainsFunc(databaseDataDirs, func(d string) bool { return target == d || strings.HasPrefix(target, d+"/") }) {
			return nil, fmt.Sprintf("mount %q: %q holds database files, which can corrupt on a network share; set force to mount it anyway", in.Name, target)
		}
		sub := strings.Trim(in.Subpath, "/")
		if sub != "" && (path.Clean(sub) != sub || sub == ".." || strings.HasPrefix(sub, "../") || strings.ContainsAny(sub, ",:\n")) {
			return nil, fmt.Sprintf("mount %q: subpath %q must be a folder inside the share", in.Name, in.Subpath)
		}
		mounts = append(mounts, store.AppShareMount{
			ServiceName: svc.Name, Name: in.Name, ShareID: shares[i].ID, ContainerPath: target, Subpath: sub, ReadOnly: in.ReadOnly,
		})
	}
	return mounts, ""
}

// handleCheckAppShares handles POST /api/v1/apps/{name}/shares/check: mounts
// each share on the app's node now and records the result.
func (rt *Router) handleCheckAppShares(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	svc, ok := rt.loadShareApp(w, r, name)
	if !ok {
		return
	}
	mounts, err := rt.networkShares.ListAppShareMounts(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: check app shares: list failed", err, slog.String("name", name))
		return
	}
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "docker access is not configured")
		return
	}
	runtime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "the app's node is not reachable: "+err.Error())
		return
	}
	// Without a master key the assertion fails and only NFS can be checked.
	resolver, _ := rt.networkShareSecrets.(sharemount.Secrets)
	mounter := sharemount.New(rt.networkShares, resolver)
	for _, m := range mounts {
		// The outcome is stored on the row, which the response reports.
		if _, err := mounter.Ensure(r.Context(), runtime, m); err != nil {
			rt.logger.Warn("api: network share check failed", slog.String("app", name), slog.String("mount", m.Name), slog.Any("error", err))
		}
	}
	rt.writeAppShares(w, r, name)
}

// shareInUse names the apps a share is attached to.
func (rt *Router) shareInUse(ctx context.Context, id string) (string, error) {
	mounts, err := rt.networkShares.ListShareMountsByShare(ctx, id)
	if err != nil {
		return "", err
	}
	var apps []string
	for _, m := range mounts {
		if !slices.Contains(apps, m.ServiceName) {
			apps = append(apps, m.ServiceName)
		}
	}
	return strings.Join(apps, ", "), nil
}

// shareClashesVolume names a volume path a network share already occupies.
func (rt *Router) shareClashesVolume(ctx context.Context, name string, volumes []store.ServiceVolume) (string, error) {
	mounts, err := rt.networkShares.ListAppShareMounts(ctx, name)
	if err != nil {
		return "", err
	}
	for _, v := range volumes {
		if slices.ContainsFunc(mounts, func(m store.AppShareMount) bool { return m.ContainerPath == v.ContainerPath }) {
			return v.ContainerPath, nil
		}
	}
	return "", nil
}
