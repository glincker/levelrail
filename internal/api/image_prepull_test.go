package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

type pullingInventory struct {
	fakeImageInventory
	pulled []string
}

func (p *pullingInventory) PullImage(_ context.Context, ref string, _ *docker.RegistryAuth) error {
	p.pulled = append(p.pulled, ref)
	return nil
}

func TestImagePrepull(t *testing.T) {
	db := openTestDB(t)
	inv := &pullingInventory{}
	logger := slog.New(slog.NewTextHandler(discardWriter{}, nil))
	rt := NewRouter(logger, testBrand(), db, WithImageInventory(func(string) (docker.ImageInventory, error) { return inv, nil }))
	cookie := loginTestSession(t, rt, db)
	do := func(body string) int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/images/prepull", body))
		return rec.Code
	}
	if c := do(`{"ref":"nginx:1.27"}`); c != http.StatusOK || len(inv.pulled) != 1 {
		t.Fatalf("status %d pulled %v, want 200 and one pull", c, inv.pulled)
	}
	if c := do(`{"ref":"-evil"}`); c != http.StatusBadRequest {
		t.Fatalf("bad ref status = %d, want 400", c)
	}
}
