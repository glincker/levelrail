package secretrotation

import (
	"context"
	"testing"
	"time"
)

type datedBackend struct {
	*fakeBackend
	created time.Time
}

func (b datedBackend) AppCreatedAt(context.Context, string) (time.Time, error) { return b.created, nil }

func TestSecretRotationReusedAppNameDoesNotInheritPolicy(t *testing.T) {
	p := basePolicy()
	p.CreatedAt = t0.AddDate(0, 0, -60)
	e, st, be, _ := newRig(p)
	e.Backend = datedBackend{fakeBackend: be, created: t0.AddDate(0, 0, -10)}
	if got := e.Sweep(context.Background()); got != 0 {
		t.Fatalf("rotated %d, want 0", got)
	}
	if _, ok := st.policies["web/JWT_SECRET"]; ok {
		t.Fatal("policy of the earlier app survived")
	}
	if be.restarts != 0 || be.values["web/JWT_SECRET"] != "old-value" {
		t.Fatal("new app was rotated or restarted")
	}
}
