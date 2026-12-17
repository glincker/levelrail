package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type authRecorder struct{ auth []*docker.RegistryAuth }

func (a *authRecorder) ManifestDigest(_ context.Context, _ string, auth *docker.RegistryAuth) (string, error) {
	a.auth = append(a.auth, auth)
	return "", nil
}

func TestImageCheckWithoutCredentialMintsNoToken(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRouter(t)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rt.registryToken = &build.RegistryTokenService{Key: key, Service: "s", TokenIssuer: "lr",
		BearerTTL: func() time.Duration { return time.Minute }, Host: func() string { return "reg.example" }}
	rt.registryTokenActive = func() bool { return true }
	seen := &authRecorder{}
	WithImageCheck(seen)(rt)

	rt.checkImageExists(context.Background(), store.DesiredService{}, store.DesiredService{Image: "reg.example/other-team/web:1"})
	if len(seen.auth) != 1 || seen.auth[0] != nil {
		t.Fatalf("lookups = %d, want one anonymous lookup", len(seen.auth))
	}
}
