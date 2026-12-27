package agent

import (
	"context"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/store"
)

func startTestAgentServer(t *testing.T, ca *CA, st EnrollStore, registry *Registry) (net.Listener, *grpc.Server) {
	t.Helper()

	creds, err := NewServerCredentials(ca, []string{"127.0.0.1"}, time.Hour)
	if err != nil {
		t.Fatalf("NewServerCredentials() error = %v", err)
	}
	// A plain TCP listener: grpc.Creds performs the TLS handshake that populates peer identity.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen() error = %v", err)
	}

	grpcServer := grpc.NewServer(grpc.Creds(creds))
	agentpb.RegisterAgentServiceServer(grpcServer, NewServer(ca, st, registry, nil))
	go func() { _ = grpcServer.Serve(listener) }()
	t.Cleanup(grpcServer.Stop)

	return listener, grpcServer
}

func openLiveTestStore(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(context.Background(), t.TempDir()+"/levelrail.db")
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing test store: %v", err)
		}
	})
	return db
}
