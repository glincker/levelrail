package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/connhub"
	"github.com/glincker/levelrail/internal/store"
)

type cloudHealthStore struct {
	AppStore
	saved store.ConnectionMeta
}

func (s *cloudHealthStore) GetConnectionMeta(context.Context, string) (store.ConnectionMeta, error) {
	return s.saved, nil
}

func (s *cloudHealthStore) UpsertConnectionMeta(_ context.Context, m store.ConnectionMeta) error {
	s.saved = m
	return nil
}

func TestRecordCloudHealth(t *testing.T) {
	st := &cloudHealthStore{}
	rt := &Router{apps: st}
	rt.recordCloudHealth(context.Background(), "bt_1", false)
	if st.saved.Health != connhub.HealthNeedsReconnect || st.saved.Ref != store.ConnectionRefBackupTarget+"bt_1" {
		t.Fatalf("saved %+v", st.saved)
	}
	rt.recordCloudHealth(context.Background(), "bt_1", true)
	if st.saved.Health != connhub.HealthOK || st.saved.HealthDetail != "" {
		t.Fatalf("saved %+v", st.saved)
	}
}
