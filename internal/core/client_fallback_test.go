//go:build !windows

package core_test

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/coreapi/corev1"
	"github.com/glincker/levelrail/internal/core"
)

// bareEngine serves only Hello so every other method answers Unimplemented.
type bareEngine struct {
	corev1.UnimplementedCoreServiceServer
}

func dialBare(t *testing.T) *grpc.ClientConn {
	t.Helper()
	sock := filepath.Join(shortDir(t), "e.sock")
	lis, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	corev1.RegisterCoreServiceServer(srv, &bareEngine{})
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	cc, err := grpc.NewClient("unix://"+sock, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cc.Close() })
	return cc
}

func TestCompatibleUsesExplicitProtocol(t *testing.T) {
	if core.Compatible(0, 5) || core.Compatible(2, 0) || !core.Compatible(core.ProtocolMajor, core.MinProtocolMinor) {
		t.Fatal("protocol check wrong")
	}
}

func TestUnimplementedMethodFallsBackToBuiltin(t *testing.T) {
	c := core.NewClient(dialBare(t), []string{"placement", "failover", "mesh", "diagnosis", "mobile", "trust"}, time.Second)
	ctx := context.Background()
	if _, err := c.Rank(ctx, api.PlaceRequest{}); err != nil {
		t.Fatalf("placement must fall back to builtin: %v", err)
	}
	if _, err := c.PlanScaleIn(ctx, api.ScaleInRequest{}); err != nil {
		t.Fatalf("failover must fall back to builtin: %v", err)
	}
	v, err := c.Decide(ctx, api.EnrollFacts{})
	if err != nil || v.Outcome != api.TrustReject {
		t.Fatalf("trust must still fail closed: %+v %v", v, err)
	}
	s, err := c.DecideSession(ctx, api.SessionFacts{})
	if err != nil || !s.Review {
		t.Fatalf("mobile must still fail closed: %+v %v", s, err)
	}
}

func TestEmptyServiceListGrantsNothing(t *testing.T) {
	c := core.NewClient(dialBare(t), nil, time.Second)
	// Builtin answers without touching the engine, so a bare engine proves nothing was granted.
	if _, err := c.Rank(context.Background(), api.PlaceRequest{}); err != nil {
		t.Fatalf("expected builtin answer: %v", err)
	}
	if v, _ := c.Decide(context.Background(), api.EnrollFacts{}); v.Outcome == api.TrustReject && v.Reason == "decision engine unavailable" {
		t.Fatal("trust went to the engine despite an empty service list")
	}
}

func TestCompatibleAcceptsProtocol10AndNewer(t *testing.T) {
	for _, minor := range []int32{0, 1, 2} {
		if !core.Compatible(core.ProtocolMajor, minor) {
			t.Fatalf("minor %d should be accepted", minor)
		}
	}
	if core.ProtocolMinor != 1 || core.MinProtocolMinor != 0 {
		t.Fatalf("contract is 1.1 and must still accept 1.0, got %d and %d", core.ProtocolMinor, core.MinProtocolMinor)
	}
}
