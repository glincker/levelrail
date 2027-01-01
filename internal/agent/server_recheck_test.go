package agent

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/store"
)

// revokingStore revokes the certificate after Session authenticated it and before it is tracked.
type revokingStore struct {
	*store.DB
}

func (s revokingStore) TouchNodeLastSeen(ctx context.Context, id string) error {
	if err := s.RevokeNodeCert(ctx, id, time.Now()); err != nil {
		return err
	}
	return s.DB.TouchNodeLastSeen(ctx, id)
}

func TestSessionRefusesCertRevokedDuringSetup(t *testing.T) {
	db := openLiveTestStore(t)
	ca, err := GenerateCA()
	if err != nil {
		t.Fatalf("GenerateCA() error = %v", err)
	}
	ts := startCertTestServer(t, ca, revokingStore{db})
	id := enrollNode(t, db, ts, "race-node")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stream, err := dialAs(t, ts.addr, id).Session(ctx)
	if err != nil {
		t.Fatalf("Session() error = %v", err)
	}
	for err == nil {
		_, err = stream.Recv()
	}
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("Recv() = %v, want PermissionDenied", err)
	}
	if _, err := ts.srv.registry.Get(id.NodeID); err == nil {
		t.Error("a revoked node was registered")
	}
}
