package backup

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// ownershipStore tells which incarnation of a name a record belongs to; fakes need not implement it.
type ownershipStore interface {
	ListDesiredDatabases(ctx context.Context) ([]store.DesiredDatabase, error)
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
	OwnsVolumeBackup(ctx context.Context, serviceName, rowInstanceID string) (bool, error)
}

type ownership struct {
	store     ownershipStore
	databases map[string]store.DesiredDatabase
	apps      map[string]bool
	volumes   map[[2]string]bool
}

func (p *Protection) loadOwnership(ctx context.Context) (*ownership, error) {
	// ref: 436660b9d0d1
	o := &ownership{databases: map[string]store.DesiredDatabase{}, apps: map[string]bool{}, volumes: map[[2]string]bool{}}
	s, ok := p.Store.(ownershipStore)
	if !ok {
		return o, nil
	}
	o.store = s
	dbs, err := s.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, fmt.Errorf("list databases: %w", err)
	}
	for _, d := range dbs {
		o.databases[d.Name] = d
	}
	apps, err := s.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	for _, a := range apps {
		o.apps[a.Name] = true
	}
	return o, nil
}

// owns is false only for a live resource that did not take this backup.
func (o *ownership) owns(ctx context.Context, h store.BackupHistory) (bool, error) {
	if h.ResourceKind != store.BackupResourceKindVolume {
		d, live := o.databases[h.DatabaseName]
		return !live || d.OwnsBackup(h.InstanceID, h.StartedAt), nil
	}
	if !o.apps[h.ServiceName] {
		return true, nil
	}
	k := [2]string{h.ServiceName, h.InstanceID}
	if v, ok := o.volumes[k]; ok {
		return v, nil
	}
	v, err := o.store.OwnsVolumeBackup(ctx, h.ServiceName, h.InstanceID)
	if err != nil {
		return false, fmt.Errorf("check owner of volume backup %q: %w", h.ID, err)
	}
	o.volumes[k] = v
	return v, nil
}

// inheritedDrill reports a drill of an earlier resource of the same name. Apps have no creation
// time, so a pruned backup's drill counts as inherited only where an earlier app is known.
func (o *ownership) inheritedDrill(d store.BackupDrill, disowned map[string]bool, oldestOwned string) bool {
	if disowned[d.BackupHistoryID] {
		return true
	}
	if d.ResourceKind == store.BackupResourceKindVolume {
		return len(disowned) > 0 && before(d.StartedAt, oldestOwned)
	}
	db, live := o.databases[d.DatabaseName]
	return live && before(d.StartedAt, db.CreatedAt)
}

func before(a, b string) bool {
	at, err1 := time.Parse(time.RFC3339, a)
	bt, err2 := time.Parse(time.RFC3339, b)
	return err1 == nil && err2 == nil && at.Before(bt)
}
