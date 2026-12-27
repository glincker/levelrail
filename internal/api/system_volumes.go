package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const auditActionSystemVolumeRemoved = "system.volume_removed"

// systemVolumeResource is one named volume this instance created, with who owns and uses it.
type systemVolumeResource struct {
	Name      string `json:"name"`
	SizeBytes *int64 `json:"size_bytes,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
	// Owner is the app (or "database:<name>") recorded in desired state or the volume's owner label.
	Owner string `json:"owner,omitempty"`
	// Mounted says a container, running or stopped, has the volume attached right now.
	Mounted bool `json:"mounted"`
	// UsedBy lists the apps whose desired state mounts the volume.
	UsedBy    []string `json:"used_by,omitempty"`
	Protected bool     `json:"protected,omitempty"`
}

// volumeOwnership maps volume name to its desired-state owner and users.
type volumeOwnership struct {
	owner  map[string]string
	usedBy map[string][]string
}

func (rt *Router) systemVolumeOwnership(ctx context.Context) (volumeOwnership, error) {
	// ref: 6ea0261684e7
	o := volumeOwnership{owner: map[string]string{}, usedBy: map[string][]string{}}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return o, err
	}
	released, err := rt.releasedVolumes(ctx)
	if err != nil {
		return o, err
	}
	for _, svc := range services {
		for _, v := range volumesInUse(svc, released) {
			o.usedBy[v] = append(o.usedBy[v], svc.Name)
			if _, ok := o.owner[v]; !ok {
				o.owner[v] = svc.Name
			}
		}
	}
	databases, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return o, err
	}
	for _, db := range databases {
		for _, n := range []string{"db-" + db.Name + "-data", "db-" + db.Name + "-certs", "db-" + db.Name + "-wal-archive"} {
			o.owner[n] = "database:" + db.Name
		}
	}
	return o, nil
}

func (rt *Router) toSystemVolume(v docker.NamedVolume, o volumeOwnership) systemVolumeResource {
	res := systemVolumeResource{Name: v.Name, CreatedAt: v.CreatedAt, Mounted: v.Mounted, UsedBy: o.usedBy[v.Name]}
	if len(res.UsedBy) == 0 && o.owner[v.Name] == "" {
		// Nothing names it, but an app whose released volume list is damaged may still need it.
		for _, k := range store.VolumeKeys(o.usedBy, v.Name) {
			res.UsedBy = append(res.UsedBy, o.usedBy[k]...)
		}
	}
	if v.SizeBytes >= 0 {
		size := v.SizeBytes
		res.SizeBytes = &size
	}
	res.Owner = o.owner[v.Name]
	if res.Owner == "" && len(res.UsedBy) > 0 {
		res.Owner = res.UsedBy[0]
	}
	if res.Owner == "" {
		res.Owner = v.Owner
	}
	res.Protected, _ = rt.volumeLock(v.Name)
	return res
}

// handleListSystemVolumes handles GET /api/v1/system/volumes: every named volume of this instance, owned or not.
// Volumes owned by an app the caller cannot see are left out.
func (rt *Router) handleListSystemVolumes(w http.ResponseWriter, r *http.Request) {
	if rt.orphanedVolumes == nil {
		writeError(w, http.StatusNotImplemented, "docker volume management is not configured on this control plane")
		return
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: list volumes: visibility", err)
		return
	}
	all, err := rt.orphanedVolumes.ListNamedVolumes(r.Context())
	if err != nil {
		rt.internalError(w, "api: list volumes failed", err)
		return
	}
	own, err := rt.systemVolumeOwnership(r.Context())
	if err != nil {
		rt.internalError(w, "api: list volumes: ownership failed", err)
		return
	}
	out := make([]systemVolumeResource, 0, len(all))
	for _, v := range all {
		res := rt.toSystemVolume(v, own)
		if res.Owner != "" && !strings.HasPrefix(res.Owner, "database:") && !canSee(res.Owner) {
			continue
		}
		out = append(out, res)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) findSystemVolume(ctx context.Context, name string) (docker.NamedVolume, bool, error) {
	all, err := rt.orphanedVolumes.ListNamedVolumes(ctx)
	if err != nil {
		return docker.NamedVolume{}, false, err
	}
	for _, v := range all {
		if v.Name == name {
			return v, true, nil
		}
	}
	return docker.NamedVolume{}, false, nil
}

// handleInspectSystemVolume returns one named volume with its owner and mount state.
//
// It handles GET /api/v1/system/volumes/{name}.
func (rt *Router) handleInspectSystemVolume(w http.ResponseWriter, r *http.Request) {
	if rt.orphanedVolumes == nil {
		writeError(w, http.StatusNotImplemented, "docker volume management is not configured on this control plane")
		return
	}
	v, found, err := rt.findSystemVolume(r.Context(), r.PathValue("name"))
	if err != nil {
		rt.internalError(w, "api: inspect volume failed", err)
		return
	}
	own, err := rt.systemVolumeOwnership(r.Context())
	if err != nil {
		rt.internalError(w, "api: inspect volume: ownership failed", err)
		return
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: inspect volume: visibility", err)
		return
	}
	res := rt.toSystemVolume(v, own)
	if !found || (res.Owner != "" && !strings.HasPrefix(res.Owner, "database:") && !canSee(res.Owner)) {
		writeError(w, http.StatusNotFound, "volume not found")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleDeleteSystemVolume removes one named volume unless it is attached or protected.
//
// It handles DELETE /api/v1/system/volumes/{name}. An owned volume needs force=true plus confirm=<name>.
// move_id says the volume is the copy a move left behind, which is checked here before removal.
// AbilityRoot like orphaned cleanup.
func (rt *Router) handleDeleteSystemVolume(w http.ResponseWriter, r *http.Request) {
	if rt.orphanedVolumes == nil {
		writeError(w, http.StatusNotImplemented, "docker volume management is not configured on this control plane")
		return
	}
	name := r.PathValue("name")
	v, found, err := rt.findSystemVolume(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: delete volume failed", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "volume not found")
		return
	}
	own, err := rt.systemVolumeOwnership(r.Context())
	if err != nil {
		rt.internalError(w, "api: delete volume: ownership failed", err)
		return
	}
	res := rt.toSystemVolume(v, own)
	if res.Protected {
		writeError(w, http.StatusConflict, "volume is protected and cannot be removed here; data left by a deleted database is removed from the orphaned volumes list")
		return
	}
	if res.Mounted {
		writeError(w, http.StatusConflict, "volume is attached to a container, stop and remove the container first")
		return
	}
	force := r.URL.Query().Get("force") == "true"
	if res.Owner != "" || len(res.UsedBy) > 0 {
		if !force {
			writeError(w, http.StatusConflict, "volume belongs to "+res.Owner+", pass force=true and confirm="+name+" to remove it")
			return
		}
		if r.URL.Query().Get("confirm") != name {
			writeError(w, http.StatusBadRequest, "confirm must equal the volume name")
			return
		}
	}
	why, err := rt.volumeMoveBlock(r.Context(), name, r.URL.Query().Get("move_id"), res)
	if err != nil {
		rt.internalError(w, "api: delete volume: move check failed", err)
		return
	}
	if why != "" {
		writeError(w, http.StatusConflict, why)
		return
	}
	if err := rt.orphanedVolumes.RemoveVolume(r.Context(), name); err != nil {
		rt.internalError(w, "api: remove volume failed", err)
		return
	}
	rt.auditSystemVolume(r, name, res.Owner, http.StatusNoContent, force)
	w.WriteHeader(http.StatusNoContent)
}

// volumeMoveBlock says why node moves forbid removing the volume, or "" when they do not.
// With a moveID the volume must be the unused source copy of that succeeded move.
func (rt *Router) volumeMoveBlock(ctx context.Context, name, moveID string, res systemVolumeResource) (string, error) {
	if rt.multiNode == nil {
		if moveID != "" {
			return "node moves are not configured, so the old copy cannot be verified", nil
		}
		return "", nil
	}
	running, err := rt.multiNode.store.ListNodeMoves(ctx, store.NodeMoveFilter{Status: store.NodeMoveStatusRunning})
	if err != nil {
		return "", fmt.Errorf("list running moves: %w", err)
	}
	for _, m := range running {
		if slices.Contains(m.Volumes, name) {
			return "a move is using this volume, wait for it to finish", nil
		}
	}
	if moveID == "" {
		return "", nil
	}
	m, err := rt.multiNode.store.GetNodeMove(ctx, moveID)
	if errors.Is(err, store.ErrNodeMoveNotFound) {
		return "move not found, so the old copy cannot be verified", nil
	} else if err != nil {
		return "", fmt.Errorf("get node move %q: %w", moveID, err)
	}
	if m.Status != store.NodeMoveStatusSucceeded || !slices.Contains(m.Volumes, name) || !rt.isLocalNode(rt.canonicalNodeID(m.FromNodeID)) {
		return "this volume is not the old copy of a finished move from this server", nil
	}
	for _, other := range running {
		if other.Kind == m.Kind && other.Resource == m.Resource {
			return m.Resource + " is being moved, wait for it to finish", nil
		}
	}
	node, err := rt.currentNode(ctx, m.Kind, m.Resource)
	if isResourceNotFound(err) {
		return m.Resource + " no longer exists, so its old copy cannot be verified", nil
	} else if err != nil {
		return "", fmt.Errorf("current node of %q: %w", m.Resource, err)
	}
	if rt.isLocalNode(rt.canonicalNodeID(node)) {
		return m.Resource + " runs on this server again and uses this volume", nil
	}
	owner, user := m.Resource, m.Resource
	if m.Kind == store.NodeMoveKindDatabase {
		owner, user = "database:"+m.Resource, ""
	}
	otherUser := slices.ContainsFunc(res.UsedBy, func(u string) bool { return u != user })
	if otherUser || (res.Owner != "" && res.Owner != owner) {
		return "something else uses this volume", nil
	}
	return "", nil
}

func (rt *Router) auditSystemVolume(r *http.Request, name, owner string, status int, force bool) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	a := rt.accessActor(r)
	detail, _ := json.Marshal(map[string]any{"volume": name, "owner": owner, "force": force})
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRoot, Method: r.Method, Path: r.URL.Path, StatusCode: status,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.UserAgent()), Action: auditActionSystemVolumeRemoved, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: save volume audit failed", "error", err.Error())
	}
}
