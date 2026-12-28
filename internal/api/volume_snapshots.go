package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/fssnapshot"
)

const maxSnapshotBody = 1 << 16

type volumeSnapshotTool interface {
	Detect(ctx context.Context, path string) (fssnapshot.Target, error)
	List(ctx context.Context, t fssnapshot.Target) ([]fssnapshot.Snapshot, error)
	Create(ctx context.Context, t fssnapshot.Target) (fssnapshot.Snapshot, error)
	Lost(ctx context.Context, t fssnapshot.Target, name string) ([]string, error)
	Rollback(ctx context.Context, t fssnapshot.Target, name string, agreed []string, unused func(context.Context) error) (string, error)
}

// newSnapshotTool is swapped in tests.
var newSnapshotTool = func() volumeSnapshotTool { return fssnapshot.New() }

type volumeMountpointer interface {
	VolumeMountpointIfExists(ctx context.Context, name string) (string, error)
}

type volumeSnapshotsResource struct {
	Supported bool                  `json:"supported"`
	Reason    string                `json:"reason,omitempty"`
	Kind      string                `json:"kind,omitempty"`
	Snapshots []fssnapshot.Snapshot `json:"snapshots"`
}

type volumeRollbackPreview struct {
	Destroys []string `json:"destroys"`
	UsedBy   []string `json:"used_by"`
}

func (rt *Router) registerVolumeSnapshotRoutes(mux *http.ServeMux) {
	// ref: 39e0038ff888
	// Instant snapshots of a volume that is its own ZFS dataset or Btrfs subvolume.
	mux.HandleFunc("GET /api/v1/system/volumes/{name}/fs-snapshots", rt.requireAbility(AbilityRoot, rt.handleListVolumeSnapshots))
	// Take one now.
	mux.HandleFunc("POST /api/v1/system/volumes/{name}/fs-snapshots", rt.requireAbility(AbilityRoot, rt.handleCreateVolumeSnapshot))
	// What a rollback would destroy and which containers must stop first.
	mux.HandleFunc("GET /api/v1/system/volumes/{name}/fs-snapshots/{snapshot}/rollback", rt.requireAbility(AbilityRoot, rt.handlePreviewVolumeRollback))
	// Put the volume back, after its name is typed and nothing uses it.
	mux.HandleFunc("POST /api/v1/system/volumes/{name}/fs-snapshots/{snapshot}/rollback", rt.requireAbility(AbilityRoot, rt.handleVolumeRollback))
	// What a cleanup would delete, then the cleanup of exactly that.
	mux.HandleFunc("GET /api/v1/system/volumes/{name}/fs-snapshots/prune", rt.requireAbility(AbilityRoot, rt.handlePreviewVolumePrune))
	// Deletes old filesystem snapshots of a volume.
	mux.HandleFunc("POST /api/v1/system/volumes/{name}/fs-snapshots/prune", rt.requireAbility(AbilityRoot, rt.handleVolumePrune))
}

// snapshotTarget resolves the volume to something snapshotable.
func (rt *Router) snapshotTarget(ctx context.Context, name string) (volumeSnapshotTool, fssnapshot.Target, error) {
	vm, ok := rt.dockerPinger.(volumeMountpointer)
	if !ok {
		return nil, fssnapshot.Target{}, errors.New("volumes cannot be read on this control plane")
	}
	path, err := vm.VolumeMountpointIfExists(ctx, name)
	if err != nil {
		return nil, fssnapshot.Target{}, err
	}
	tool := newSnapshotTool()
	target, err := tool.Detect(ctx, path)
	return tool, target, err
}

var errVolumeInUse = errors.New("stop the containers that use this volume first")

// mountsVolume reports whether m reaches the volume by name, or by a path inside or above it.
func mountsVolume(m docker.ContainerMount, volume, path string) bool {
	if m.Volume != "" && m.Volume == volume {
		return true
	}
	if m.Source == "" {
		return false
	}
	src := filepath.Clean(m.Source)
	within := func(p, dir string) bool { return p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/") }
	return within(src, path) || within(path, src)
}

// volumeUsers names the containers that use the volume or may start again by themselves. An error means unknown.
func (rt *Router) volumeUsers(ctx context.Context, volume, path string) ([]string, error) {
	dc, ok := rt.dockerPinger.(runtimeContainers)
	if !ok {
		return nil, errors.New("running containers cannot be read")
	}
	all, err := dc.ListLocalContainers(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, c := range all {
		if !slices.ContainsFunc(c.Mounts, func(m docker.ContainerMount) bool { return mountsVolume(m, volume, path) }) {
			continue
		}
		if !c.Running && !c.Active {
			full, err := dc.InspectLocalContainer(ctx, c.Name)
			if err != nil {
				return nil, err
			}
			// A stopped container with another policy stays stopped when Docker restarts.
			if !full.Running && full.RestartPolicy != "always" {
				continue
			}
		}
		out = append(out, c.Name)
	}
	return out, nil
}

func (rt *Router) writeFSSnapshotError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errVolumeInUse):
		writeCodedError(w, http.StatusConflict, "volume_in_use", err.Error())
	case errors.Is(err, fssnapshot.ErrChanged):
		writeCodedError(w, http.StatusConflict, "plan_changed", err.Error())
	case errors.Is(err, fssnapshot.ErrNoSnapshot):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, fssnapshot.ErrUnsupported), errors.Is(err, fssnapshot.ErrNewerForeign):
		writeError(w, http.StatusConflict, err.Error())
	default:
		rt.internalError(w, "api: volume snapshots: failed", err)
	}
}

func (rt *Router) handleListVolumeSnapshots(w http.ResponseWriter, r *http.Request) {
	out := volumeSnapshotsResource{Snapshots: []fssnapshot.Snapshot{}}
	tool, target, err := rt.snapshotTarget(r.Context(), r.PathValue("name"))
	if err != nil {
		out.Reason = err.Error()
		writeJSON(w, http.StatusOK, out)
		return
	}
	snaps, err := tool.List(r.Context(), target)
	if err != nil {
		rt.writeFSSnapshotError(w, err)
		return
	}
	out.Supported, out.Kind, out.Snapshots = true, target.Kind, snaps
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleCreateVolumeSnapshot(w http.ResponseWriter, r *http.Request) {
	tool, target, err := rt.snapshotTarget(r.Context(), r.PathValue("name"))
	if err != nil {
		rt.writeFSSnapshotError(w, err)
		return
	}
	s, err := tool.Create(r.Context(), target)
	if err != nil {
		rt.writeFSSnapshotError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, s)
}

func (rt *Router) handlePreviewVolumeRollback(w http.ResponseWriter, r *http.Request) {
	tool, target, err := rt.snapshotTarget(r.Context(), r.PathValue("name"))
	if err != nil {
		rt.writeFSSnapshotError(w, err)
		return
	}
	lost, err := tool.Lost(r.Context(), target, r.PathValue("snapshot"))
	if err != nil {
		rt.writeFSSnapshotError(w, err)
		return
	}
	users, err := rt.volumeUsers(r.Context(), r.PathValue("name"), target.Path)
	if err != nil {
		rt.writeFSSnapshotError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, volumeRollbackPreview{Destroys: lost, UsedBy: users})
}

func (rt *Router) handleVolumeRollback(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeJSON[struct {
		Confirm string `json:"confirm"`
		// Destroys repeats the preview, so a snapshot taken since is never lost unseen.
		Destroys []string `json:"destroys"`
	}](w, r, maxSnapshotBody)
	if !ok {
		return
	}
	name, snapshot := r.PathValue("name"), r.PathValue("snapshot")
	if body.Confirm != name {
		writeError(w, http.StatusBadRequest, "type the volume name as confirm")
		return
	}
	tool, target, err := rt.snapshotTarget(r.Context(), name)
	if err != nil {
		rt.writeFSSnapshotError(w, err)
		return
	}
	kept, err := tool.Rollback(context.WithoutCancel(r.Context()), target, snapshot, body.Destroys, func(ctx context.Context) error {
		users, err := rt.volumeUsers(ctx, name, target.Path)
		if err == nil && len(users) > 0 {
			err = errVolumeInUse
		}
		return err
	})
	if err != nil {
		rt.logger.Warn("api: volume rollback failed", slog.String("volume", name), slog.String("error", err.Error()))
		rt.writeFSSnapshotError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "rolled back", "previous_data": kept})
}
