package api

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/store"
)

// receivingRuntime is a remote node that takes images from the control plane.
type receivingRuntime struct {
	docker.Runtime
	err    error
	pulled []string
}

func (r *receivingRuntime) CheckImageDelivery(context.Context, string) error { return r.err }

func (r *receivingRuntime) PullImage(_ context.Context, ref string, _ *docker.RegistryAuth) error {
	r.pulled = append(r.pulled, ref)
	return r.err
}

func TestNodeMove_BuiltImageIsSentOrTheMoveIsRefused(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	node := &receivingRuntime{}
	rt := NewRouter(discardLogger(), testBrand(), db, WithExecRuntime(func(string) (docker.Runtime, error) { return node, nil }))
	const ref = "web:abc1234"
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: ref, ImageID: "sha256:aa", ImageIDRef: ref}); err != nil {
		t.Fatal(err)
	}
	if built, err := db.ImageBuiltHere(ctx, ref); err != nil || !built {
		t.Fatalf("ImageBuiltHere = %v, %v", built, err)
	}
	if built, err := db.ImageBuiltHere(ctx, "nginx:1"); err != nil || built {
		t.Fatalf("ImageBuiltHere for a registry image = %v, %v", built, err)
	}
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	ex := &moveExecutor{rt: rt}
	move := store.NodeMove{Kind: store.NodeMoveKindApp, Resource: "web", ToNodeID: "n2"}

	if err := ex.checkImageDelivery(ctx, svc, "n2"); err != nil {
		t.Fatalf("a node that takes images was refused: %v", err)
	}
	if detail, err := ex.PrePull(ctx, move); err != nil || !strings.HasPrefix(detail, "sent ") || len(node.pulled) != 1 {
		t.Fatalf("PrePull = %q, %v, pulled %v", detail, err, node.pulled)
	}

	node.err = agent.ErrImageDeliveryUnsupported
	if err := ex.checkImageDelivery(ctx, svc, "n2"); !nodemove.IsPermanent(err) || !strings.Contains(err.Error(), "upgrade the agent") {
		t.Fatalf("old agent: %v", err)
	}
	if _, err := ex.PrePull(ctx, move); !errors.Is(err, nodemove.ErrImageUndelivered) {
		t.Fatalf("PrePull on an old agent = %v", err)
	}
}
