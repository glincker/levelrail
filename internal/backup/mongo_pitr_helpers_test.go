package backup

import (
	"bytes"
	"context"
	"io"
	"sort"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

type pitrBucket struct {
	mu      sync.Mutex
	objects map[string][]byte
}

func (m *pitrBucket) Upload(_ context.Context, _ Destination, key string, r io.Reader, _ int64) error {
	body, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[key] = body
	return nil
}

func (m *pitrBucket) Download(_ context.Context, _ Destination, key string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return io.NopCloser(bytes.NewReader(m.objects[key])), nil
}

func (m *pitrBucket) Delete(_ context.Context, _ Destination, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objects, key)
	return nil
}

func (m *pitrBucket) List(_ context.Context, _ Destination, prefix string) ([]RemoteObject, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []RemoteObject
	for k, v := range m.objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, RemoteObject{Key: k, Size: int64(len(v))})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

type mongoLiveStore struct {
	backup        store.BackupHistory
	history       store.PITRRestoreHistory
	status, error string
}

func (s *mongoLiveStore) GetBackupHistory(context.Context, string) (store.BackupHistory, error) {
	return s.backup, nil
}

func (s *mongoLiveStore) GetBackupTarget(context.Context, string) (store.BackupTarget, error) {
	return store.BackupTarget{ID: "t1", Endpoint: LocalEndpointScheme + "unused"}, nil
}

func (s *mongoLiveStore) StartPITRRestoreHistory(_ context.Context, h store.PITRRestoreHistory) error {
	s.history = h
	return nil
}

func (s *mongoLiveStore) NotePITRRestoreHistory(context.Context, string, string) error { return nil }

func (s *mongoLiveStore) FinishPITRRestoreHistory(_ context.Context, _, status, errMsg, _ string) error {
	s.status, s.error = status, errMsg
	return nil
}

func (s *mongoLiveStore) GetConditions(context.Context, string) ([]reconcile.Condition, error) {
	return []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue}}, nil
}

func (s *mongoLiveStore) UpdateDatabaseSuspended(context.Context, string, bool) error {
	return nil
}
