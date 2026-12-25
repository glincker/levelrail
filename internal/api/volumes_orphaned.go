package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/reconcile/tailscale"
	"github.com/glincker/levelrail/internal/store"
)

// orphanVolumeEngines are the engines whose data directory records the writing major.
var orphanVolumeEngines = []string{store.EnginePostgres, store.EngineMySQL, store.EngineMariaDB}

// orphanVolumeEngineMajor reads the on-disk engine and major of a leftover database data volume, empty when unreadable.
func (rt *Router) orphanVolumeEngineMajor(ctx context.Context, volume string) (engine, major string) {
	rd, ok := rt.orphanedVolumes.(database.VolumeFileReader)
	if !ok || !strings.HasPrefix(volume, "db-") || !strings.HasSuffix(volume, "-data") {
		return "", ""
	}
	ctx, cancel := context.WithTimeout(ctx, leftoverVolumeTimeout())
	defer cancel()
	for _, e := range orphanVolumeEngines {
		if m := database.DetectVolumeMajor(ctx, rd, e, volume); m != "" {
			return e, m
		}
	}
	return "", ""
}

// orphanedVolumeResource is one Docker volume GET
// /api/v1/system/volumes/orphaned reports as no longer referenced by
// any app, database, or storage attachment in this control plane's
// current desired state. SizeBytes is nil when the volume driver didn't
// report a size (docker.NamedVolume.SizeBytes == -1), never a fabricated
// 0, so the frontend can distinguish "empty volume" from "unknown size."
type orphanedVolumeResource struct {
	Name      string `json:"name"`
	SizeBytes *int64 `json:"size_bytes,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
	// Engine and Version are the database engine and major the volume's data directory was written by, when readable.
	Engine  string `json:"engine,omitempty"`
	Version string `json:"version,omitempty"`
	// NodeID and NodeName are empty for the control plane's own server.
	NodeID   string `json:"node_id,omitempty"`
	NodeName string `json:"node_name,omitempty"`
	// MovedFrom is "kind/name" when a finished move left this copy behind.
	MovedFrom string `json:"moved_from,omitempty"`
	// Unverified marks a volume on another server that nothing proves this control plane made; cleanup refuses it.
	Unverified bool `json:"unverified,omitempty"`
	// Unreachable marks a server that could not be checked; Name is empty.
	Unreachable bool `json:"unreachable,omitempty"`
}

func toOrphanedVolumeResource(v docker.NamedVolume) orphanedVolumeResource {
	res := orphanedVolumeResource{Name: v.Name, CreatedAt: v.CreatedAt}
	if v.SizeBytes >= 0 {
		size := v.SizeBytes
		res.SizeBytes = &size
	}
	return res
}

// handleListOrphanedVolumes lists volumes that no app uses any more.
//
// handleListOrphanedVolumes handles GET
// /api/v1/system/volumes/orphaned: every named Docker volume this
// instance created (docker.Client.ListNamedVolumes) that current
// desired state no longer references (computeOrphanedVolumes below).
// Detection only, no deletion: the same read/destructive-action split
// DockerDiskUsager/DockerPruner already establish for system/status
// versus system/prune. AbilityRead, matching that same read side.
func (rt *Router) handleListOrphanedVolumes(w http.ResponseWriter, r *http.Request) {
	if rt.orphanedVolumes == nil {
		writeError(w, http.StatusNotImplemented, "docker volume management is not configured on this control plane")
		return
	}

	out, err := rt.leftoverVolumes(r.Context())
	if err != nil {
		rt.internalError(w, "api: list orphaned volumes failed", err)
		return
	}
	if out == nil {
		out = []orphanedVolumeResource{}
	}
	writeJSON(w, http.StatusOK, out)
}

// cleanupOrphanedVolumesRequest is POST
// /api/v1/system/volumes/orphaned/cleanup's request body: the exact set
// of volume names an operator confirmed after reviewing GET
// .../orphaned's own results, never an implicit "delete everything
// currently orphaned." Mirrors the explicit-confirmation shape every
// other destructive UI flow in this codebase uses (e.g.
// DeleteAppDialog), just at the API layer: the frontend is expected to
// show the list, let the operator pick, and send exactly those names
// back.
type cleanupOrphanedVolumesRequest struct {
	Names []string `json:"names"`
	// NodeID is the server holding the names, empty for the control plane's own.
	NodeID string `json:"node_id,omitempty"`
}

// cleanupOrphanedVolumesResponse reports exactly what happened per
// requested name, the same "report what happened, don't just say done"
// shape systemPruneResponse already establishes for POST /system/prune.
type cleanupOrphanedVolumesResponse struct {
	Removed        []string `json:"removed"`
	ReclaimedBytes uint64   `json:"reclaimed_bytes"`
	// Skipped holds a requested name that is no longer orphaned by the
	// time cleanup actually ran (e.g. a live app started referencing it
	// again between the operator's own list and confirm), the TOCTOU
	// guard this handler applies by recomputing orphan status itself
	// rather than trusting the client-supplied list blindly.
	Skipped []string `json:"skipped,omitempty"`
	Errors  []string `json:"errors,omitempty"`
}

const unverifiedVolume = "not verified as a volume of this control plane, not removed"

// handleCleanupOrphanedVolumes handles POST
// /api/v1/system/volumes/orphaned/cleanup: deletes exactly the volumes
// named in the request body, after re-confirming each one is still
// genuinely orphaned right now (see cleanupOrphanedVolumesResponse's own
// doc comment on Skipped). AbilityRoot, the same fleet-wide, no-undo
// tier POST /system/prune sits behind, not AbilityWrite.
func (rt *Router) handleCleanupOrphanedVolumes(w http.ResponseWriter, r *http.Request) {
	if rt.orphanedVolumes == nil {
		writeError(w, http.StatusNotImplemented, "docker volume management is not configured on this control plane")
		return
	}

	var req cleanupOrphanedVolumesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(req.Names) == 0 {
		writeError(w, http.StatusBadRequest, "names is required: select at least one volume to remove")
		return
	}

	// "", "local" and the stored id name one server, so a Deny on its id must cover all three.
	authzID := req.NodeID
	if rt.volumeNode(authzID) == "" {
		authzID = rt.localNodeID
	}
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusNotFound, "server not found"), nodeRef(authzID)) {
		return
	}
	if !rt.authorizeDatabaseVolumes(w, r, req.Names) {
		return
	}
	node := rt.volumeNode(req.NodeID)
	defer lockVolumeDatabases(req.Names)()
	removable, unverified, err := rt.removableOn(r.Context(), node)
	if errors.Is(err, errServerUnreachable) {
		writeError(w, http.StatusBadGateway, "that server could not be reached, nothing was removed")
		return
	}
	if err != nil {
		rt.internalError(w, "api: cleanup orphaned volumes: compute failed", err)
		return
	}

	resp := cleanupOrphanedVolumesResponse{
		Removed: []string{},
		Skipped: []string{},
	}
	var owners databaseVolumeOwners
	if slices.ContainsFunc(req.Names, isDatabaseVolume) {
		if owners, err = rt.databaseVolumeOwners(r.Context()); err != nil {
			rt.internalError(w, "api: cleanup orphaned volumes: database owners failed", err)
			return
		}
	}
	var refused []string
	for _, name := range req.Names {
		v, ok := removable[name]
		var prot bool
		var why string
		switch {
		case !isDatabaseVolume(name):
			prot, why = rt.volumeLock(name)
		case ok:
			why = owners.refusal(v)
			prot = why != ""
		default:
			why = owners.held(name)
			prot = why != ""
		}
		switch {
		case prot:
			refused = append(refused, name+": "+why)
		case unverified[name]:
			refused = append(refused, name+": "+unverifiedVolume)
		}
		if !ok || prot {
			resp.Skipped = append(resp.Skipped, name)
			continue
		}
		if err := rt.removeVolumeOn(r.Context(), volumeTarget{node: node, name: name}); err != nil {
			resp.Errors = append(resp.Errors, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		resp.Removed = append(resp.Removed, name)
		if isDatabaseVolume(name) {
			// The request audit row does not hold the body, so destroyed database data is named here.
			rt.auditSystemVolume(r, name, "", http.StatusOK, false)
		}
		if v.SizeBytes > 0 {
			resp.ReclaimedBytes += uint64(v.SizeBytes)
		}
	}
	if len(resp.Skipped) == 0 {
		resp.Skipped = nil
	}
	if len(resp.Errors) > 0 {
		rt.logger.Error("api: cleanup orphaned volumes: one or more removals failed", slog.Any("errors", resp.Errors))
	}
	resp.Errors = append(resp.Errors, refused...)

	writeJSON(w, http.StatusOK, resp)
}

// computeOrphanedVolumes lists this instance's own named Docker volumes
// (docker.Client.ListNamedVolumes) and filters down to the ones no
// currently-desired app service or database references by name: an app
// or database whose desired state row was deleted leaves its volume
// behind exactly this way, since neither EnsureVolume's own callers nor
// database.Controller.Teardown ever remove a named volume (see those
// functions' own doc comments). A volume still mounted into a container
// is never flagged even if desired state has somehow lost track of it,
// the same second, independent signal PruneAnonymousVolumes' own
// mountedVolumeNames check already provides defense in depth with.
func (rt *Router) computeOrphanedVolumes(ctx context.Context) ([]docker.NamedVolume, error) {
	all, err := rt.orphanedVolumes.ListNamedVolumes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list named volumes: %w", err)
	}
	if len(all) == 0 {
		return nil, nil
	}

	desired, err := rt.desiredVolumeNames(ctx)
	if err != nil {
		return nil, err
	}
	busy, err := rt.busyVolumes(ctx)
	if err != nil {
		return nil, err
	}

	var orphans []docker.NamedVolume
	for _, v := range all {
		if store.VolumeListed(desired, v.Name) || store.VolumeListed(busy, v.Name) || v.Mounted {
			continue
		}
		orphans = append(orphans, v)
	}
	return orphans, nil
}

// desiredVolumeNames is every Docker volume name this control plane's
// current desired state still references: every application service's
// own ServiceVolume.Name (already the resolved Docker volume name,
// store.ServiceVolume's own doc comment), plus every managed database's
// data and certs volume names. The data/certs formulas
// ("db-"+name+"-data", "db-"+name+"-certs") are duplicated here from
// internal/reconcile/database's own unexported dataVolumeName/
// certsVolumeName rather than imported, the same "reconciler-core
// package is out of scope to modify for this feature" reasoning
// desiredContainerNames (system_prune.go) already gives for duplicating
// that package's containerName formula. Including the certs name
// unconditionally, even for a database that never had TLS enabled and so
// never actually got one created, is harmless: it just never matches
// anything ListNamedVolumes returns.
func (rt *Router) desiredVolumeNames(ctx context.Context) (map[string]bool, error) {
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list desired services: %w", err)
	}
	databases, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, fmt.Errorf("list desired databases: %w", err)
	}

	released, err := rt.releasedVolumes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list released volumes: %w", err)
	}

	names := make(map[string]bool, len(services)*2+len(databases)*2)
	for _, svc := range services {
		for _, v := range volumesInUse(svc, released) {
			names[v] = true
		}
	}
	for _, db := range databases {
		names["db-"+db.Name+"-data"] = true
		names["db-"+db.Name+"-certs"] = true
		names["db-"+db.Name+"-wal-archive"] = true
	}
	snapshots, err := rt.majorUpgrades.ListMajorUpgradeSnapshots(ctx)
	if err != nil {
		return nil, fmt.Errorf("list major upgrade snapshots: %w", err)
	}
	for _, u := range snapshots {
		names[u.SnapshotVolume] = true
	}
	runs, err := rt.majorUpgrades.ListActiveDBUpgradeRuns(ctx)
	if err != nil {
		return nil, fmt.Errorf("list running upgrades: %w", err)
	}
	for _, r := range runs {
		names[r.SnapshotVolume] = true
	}
	platform, err := tailscale.DesiredVolumes(ctx, rt.tailscale, rt.brand.ShortName)
	if err != nil {
		return nil, fmt.Errorf("list platform volumes: %w", err)
	}
	for _, n := range platform {
		names[n] = true
	}
	return names, nil
}
