package api

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestRevertPanickedComposeMove(t *testing.T) {
	for _, tc := range []struct{ name, phase, want string }{
		{"nothing touched", composeMovePreflight, store.ComposeMoveFailed},
		{"revert fails", composeMoveCopy, store.ComposeMoveRunning},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			rt.execRuntime = func(string) (docker.Runtime, error) { return nil, errors.New("node unreachable") }
			ctx := context.Background()
			move := store.ComposeMove{AppID: "shop", ToNodeID: "n2", Status: store.ComposeMoveRunning, Phase: tc.phase,
				Members: []store.ComposeMoveMember{{Name: "shop-web", FromNodeID: "n1"}}}
			if err := db.SaveComposeMove(ctx, move); err != nil {
				t.Fatal(err)
			}
			rt.revertPanickedComposeMove(ctx, db, "shop")
			got, err := db.GetComposeMove(ctx, "shop")
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != tc.want {
				t.Errorf("status = %q, want %q", got.Status, tc.want)
			}
		})
	}
}
