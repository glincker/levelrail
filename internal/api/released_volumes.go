package api

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/glincker/levelrail/internal/store"
)

const (
	msgMoveReleasedUnreadable = "the settings of the last release of app %q cannot be read, so it is not known which data it starts with: deploy it first, then move it"
	msgMoveReleasedFolders    = "app %q still runs with host directories from its last release, which cannot be copied between nodes: deploy its saved changes first, or move the data by hand"
)

type releasedVolumeStore interface {
	ReleasedVolumes(ctx context.Context) (map[string][]string, error)
}

// releasedVolumes lists the volumes the kept copies mount, by app. No copy is opened, so an unreadable one still
// protects its data.
func (rt *Router) releasedVolumes(ctx context.Context) (map[string][]string, error) {
	// ref: a594b4775a88
	st, ok := rt.apps.(releasedVolumeStore)
	if !ok {
		return nil, nil
	}
	return st.ReleasedVolumes(ctx)
}

// volumesInUse is what svc mounts now or would mount when it comes back on its released settings. It can hold
// store.EveryVolumeOf, so a set of these names is read with store.VolumeListed.
func volumesInUse(svc store.DesiredService, released map[string][]string) []string {
	out := serviceVolumes(svc)
	for _, v := range released[svc.Name] {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// volumesToMove names the volumes that have to follow svc to another node: the saved ones, and those of the
// release it starts with there while changes wait for approval.
func (rt *Router) volumesToMove(ctx context.Context, svc store.DesiredService) ([]string, error) {
	rec, err := rt.releasedCopy(ctx, svc)
	if err != nil {
		return nil, fmt.Errorf("check released settings: %w", err)
	}
	if rec == nil {
		return serviceVolumes(svc), nil
	}
	names := rec.Volumes
	if slices.Contains(names, store.EveryVolumeOf(svc.Name)) {
		// The stored list is damaged. The sealed copy has it too; without that every volume of the app counts.
		if s, err := rt.openReleased(ctx, rec); err == nil {
			names = s.VolumeNames()
		}
	}
	return volumesInUse(svc, map[string][]string{svc.Name: names}), nil
}

// withReleasedMounts returns svc with the volumes its released settings mount added to the saved ones. refusal says
// why it cannot move at all, "" when it can.
func (rt *Router) withReleasedMounts(ctx context.Context, svc store.DesiredService) (out store.DesiredService, refusal string, err error) {
	rec, err := rt.releasedCopy(ctx, svc)
	if err != nil {
		return svc, "", fmt.Errorf("check released settings: %w", err)
	}
	if rec == nil {
		return svc, "", nil
	}
	s, err := rt.openReleased(ctx, rec)
	if err != nil {
		rt.logger.Error("api: move app: released settings unreadable", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return svc, fmt.Sprintf(msgMoveReleasedUnreadable, svc.Name), nil
	}
	if len(s.BindMounts) > 0 && len(svc.BindMounts) == 0 {
		return svc, fmt.Sprintf(msgMoveReleasedFolders, svc.Name), nil
	}
	svc.Volumes = slices.Clone(svc.Volumes)
	for _, v := range s.Volumes {
		if !slices.ContainsFunc(svc.Volumes, func(have store.ServiceVolume) bool { return have.Name == v.Name }) {
			svc.Volumes = append(svc.Volumes, v)
		}
	}
	return svc, "", nil
}
