package agent

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type lastNodeStatus struct {
	EnrollStore
	status store.NodeStatus
}

func (l *lastNodeStatus) UpdateNodeStatus(_ context.Context, _ string, status store.NodeStatus) error {
	l.status = status
	return nil
}

func TestLateOfflineMarkKeepsReconnectedNodeOnline(t *testing.T) {
	st := &lastNodeStatus{}
	s := NewServer(nil, st, NewRegistry(), nil)
	ctx := context.Background()
	old := s.trackSession("n1", nil)
	if !s.untrackSession("n1", old) {
		t.Fatal("the only session was not current")
	}
	s.trackSession("n1", nil)
	s.markOnline(ctx, "n1")
	s.markOfflineUnlessReconnected(ctx, "n1")
	if st.status != store.NodeStatusOnline {
		t.Fatalf("status = %q, want online", st.status)
	}
	s.sessions = map[string]*liveSession{}
	s.markOfflineUnlessReconnected(ctx, "n1")
	if st.status != store.NodeStatusOffline {
		t.Fatalf("status = %q, want offline", st.status)
	}
}
