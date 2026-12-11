package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

const protectBatch = 200

// ProtectStore is the store surface that protecting newly attached volumes needs.
type ProtectStore interface {
	ListPendingVolumeProtections(ctx context.Context, limit int) ([]store.PendingVolumeProtection, error)
	DeletePendingVolumeProtection(ctx context.Context, p store.PendingVolumeProtection) error
	GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	ListEphemeralServiceNames(ctx context.Context) (map[string]bool, error)
	ListBackupTargets(ctx context.Context) ([]store.BackupTarget, error)
	GetServiceVolumeBackupSchedule(ctx context.Context, serviceName, volumeName string) (store.ServiceVolumeBackupConfig, error)
	SetServiceVolumeBackupSchedule(ctx context.Context, serviceName, volumeName, targetID, schedule string, retain, retainDays int, sqlitePath string) error
	SetVolumeBackupPolicy(ctx context.Context, p store.VolumeBackupPolicy) error
}

// VolumeProtector gives each newly attached volume a daily schedule once a target exists.
type VolumeProtector struct {
	Store ProtectStore
	// Enabled off drops the queue, so turning it on later never reaches back.
	Enabled func(ctx context.Context) bool
	// PreferredTarget, when it returns an id, is the only target used.
	PreferredTarget func(ctx context.Context) string
	Schedule        func(ctx context.Context) string
	Retention       func(ctx context.Context) RetentionPolicy
	Logger          *slog.Logger
}

// Run handles one batch of the queue. A volume that already has a schedule row, even a
// cleared one, is the user's choice and is left alone.
func (p *VolumeProtector) Run(ctx context.Context) error {
	// ref: 55c434837e26
	pending, err := p.Store.ListPendingVolumeProtections(ctx, protectBatch)
	if err != nil || len(pending) == 0 {
		return err
	}
	enabled := p.Enabled(ctx)
	var targetID string
	var skip map[string]bool
	if enabled {
		if targetID, err = p.target(ctx); err != nil || targetID == "" {
			return err
		}
		if skip, err = p.Store.ListEphemeralServiceNames(ctx); err != nil {
			return err
		}
	}
	var errs []error
	for _, v := range pending {
		if enabled && !skip[v.ServiceName] && !store.IsCanaryService(v.ServiceName) {
			if err := p.protect(ctx, v, targetID); err != nil {
				errs = append(errs, fmt.Errorf("protect %q of %q: %w", v.DockerName, v.ServiceName, err))
				continue
			}
		}
		if err := p.Store.DeletePendingVolumeProtection(ctx, v); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// target prefers an off disk destination: a copy beside the volume is not a backup.
func (p *VolumeProtector) target(ctx context.Context) (string, error) {
	targets, err := p.Store.ListBackupTargets(ctx)
	if err != nil {
		return "", err
	}
	want := p.PreferredTarget(ctx)
	local := ""
	for _, t := range targets {
		switch {
		case want != "":
			if t.ID == want {
				return t.ID, nil
			}
		case !strings.HasPrefix(t.Endpoint, store.LocalEndpointScheme):
			return t.ID, nil
		case local == "":
			local = t.ID
		}
	}
	return local, nil
}

func (p *VolumeProtector) protect(ctx context.Context, v store.PendingVolumeProtection, targetID string) error {
	svc, err := p.Store.GetDesiredService(ctx, v.ServiceName)
	if errors.Is(err, store.ErrServiceNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	attached := false
	for _, sv := range svc.Volumes {
		attached = attached || sv.Name == v.DockerName
	}
	if !attached {
		return nil
	}
	name := strings.TrimPrefix(v.DockerName, store.ServiceVolumeName(v.ServiceName, ""))
	_, err = p.Store.GetServiceVolumeBackupSchedule(ctx, v.ServiceName, name)
	if !errors.Is(err, store.ErrServiceVolumeBackupNotFound) {
		return err
	}
	keep := p.Retention(ctx)
	if err := p.Store.SetVolumeBackupPolicy(ctx, store.VolumeBackupPolicy{
		ServiceName: v.ServiceName, VolumeName: name,
		RetainDaily: keep.Daily, RetainWeekly: keep.Weekly, RetainMonthly: keep.Monthly,
	}); err != nil {
		return err
	}
	// No count or age rule: the daily, weekly and monthly policy owns retention.
	if err := p.Store.SetServiceVolumeBackupSchedule(ctx, v.ServiceName, name, targetID, p.Schedule(ctx), 0, 0, ""); err != nil {
		return err
	}
	if p.Logger != nil {
		p.Logger.Info("backup: new volume protected", slog.String("service", v.ServiceName), slog.String("volume", name))
	}
	return nil
}
