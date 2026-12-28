package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/rehydrate"
	"github.com/glincker/levelrail/internal/store"
)

// HasData reports files in a volume. Without a node runtime there is nothing to look with.
func (r rehydrateRestorer) HasData(ctx context.Context, v rehydrate.Volume) (bool, error) {
	// ref: 849eb7887315
	if r.rt.execRuntime == nil {
		return false, nil
	}
	svc, err := r.rt.apps.GetDesiredService(ctx, v.App)
	if err != nil {
		return false, err
	}
	dockerName, ok := store.ServiceVolumeDockerName(*svc, v.Name)
	if !ok {
		return false, store.ErrServiceVolumeNotFound
	}
	node, err := r.rt.execRuntime(svc.NodeID)
	if err != nil {
		return false, errors.New("the node holding this volume cannot be reached")
	}
	empty, err := backup.VolumeEmpty(ctx, node, dockerName)
	if err != nil {
		return false, errors.New("this volume could not be checked for files")
	}
	return !empty, nil
}

// CheckSpace refuses a new restore when the work directory is short on disk.
func (r rehydrateRestorer) CheckSpace() error {
	if err := backup.CheckWorkDirSpace(); err != nil {
		r.rt.logger.Warn("api: data recovery: disk space check failed", slog.String("error", err.Error()))
		return errors.New("not enough free disk space, free some or lower APP_MIN_BACKUP_DISK_MB")
	}
	return nil
}

// rehydrateApps stops and starts apps around a whole-server recovery.
type rehydrateApps struct{ rt *Router }

func (a rehydrateApps) Dependencies(ctx context.Context) (map[string][]string, error) {
	svcs, err := a.rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, s := range svcs {
		for _, ref := range s.DatabaseEnv {
			if !slices.Contains(out[s.Name], ref.Database) {
				out[s.Name] = append(out[s.Name], ref.Database)
			}
		}
	}
	return out, nil
}

func (a rehydrateApps) Stopped(ctx context.Context, app string) (bool, error) {
	svc, err := a.rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return false, err
	}
	return svc.Suspended, nil
}

func (a rehydrateApps) Hold(ctx context.Context, app string) error {
	_, err := a.rt.stopAppForRestore(ctx, app)
	return err
}

func (a rehydrateApps) Release(ctx context.Context, app string) error {
	return a.rt.resumeStoppedApp(ctx, app)
}

// ResumeDataRecovery finishes a data recovery that a restart cut off.
func (rt *Router) ResumeDataRecovery(ctx context.Context) {
	svc, err := rt.rehydrateInit()
	if err == nil {
		err = svc.Resume(ctx)
	}
	if err != nil && !errors.Is(err, rehydrate.ErrNothingToRetry) {
		rt.logger.Warn("api: resume data recovery failed", slog.String("error", err.Error()))
	}
}

// handleRehydrateCancel stops data recovery: no new item starts, running ones finish.
func (rt *Router) handleRehydrateCancel(w http.ResponseWriter, r *http.Request) {
	if !rt.hostAdminCaller(w, r, msgRehydrateAdmin) {
		return
	}
	svc, ok := rt.rehydrateService(w)
	if !ok {
		return
	}
	running, err := svc.Cancel(r.Context())
	if err != nil {
		rt.internalError(w, "api: rehydrate cancel: save failed", err)
		return
	}
	if !running {
		writeError(w, http.StatusConflict, "no recovery run is in progress")
		return
	}
	rep, _, err := svc.Report(r.Context())
	if err != nil {
		rt.internalError(w, "api: rehydrate cancel: load report failed", err)
		return
	}
	writeJSON(w, http.StatusAccepted, rep)
}
