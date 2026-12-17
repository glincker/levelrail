package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/store"
)

func TestImageCheckSendsLoginOnlyToItsRegistry(t *testing.T) {
	t.Parallel()
	var sent []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = append(sent, r.Header.Get("Authorization"))
		w.Header().Set("Docker-Content-Digest", "sha256:"+strings.Repeat("a", 64))
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "https://")

	rt, db := newTestRouterWithRegistryCredentialSecrets(t, &fakeRegistryCredentialSecretsSetter{resolveValue: "pw"})
	WithImageCheck(imageupdate.HTTPTagLister{Client: srv.Client()})(rt)
	ctx := context.Background()
	for _, c := range []store.RegistryCredential{
		{ID: "own", Name: "own", RegistryHost: host, Username: "u"},
		{ID: "other", Name: "other", RegistryHost: "registry.example.com", Username: "u"},
	} {
		if err := db.SaveRegistryCredential(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		credential string
		withAuth   bool
	}{{"other", false}, {"own", true}} {
		sent = nil
		warning, found := rt.checkImageExists(ctx, store.DesiredService{}, store.DesiredService{Image: host + "/team/web:1", RegistryCredentialID: tt.credential})
		if warning != "" || !found || len(sent) != 1 || (sent[0] != "") != tt.withAuth {
			t.Fatalf("credential %s: warning=%q found=%v requests=%d", tt.credential, warning, found, len(sent))
		}
	}
}

func TestImageCheckReachesPrivateNetworksOnlyForKnownRegistries(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	WithImageCheck(imageupdate.HTTPTagLister{})(rt)
	ctx := context.Background()
	if err := db.SaveRegistryCredential(ctx, store.RegistryCredential{ID: "rc", Name: "lan", RegistryHost: "10.0.0.5:5000", Username: "u"}); err != nil {
		t.Fatal(err)
	}
	for image, public := range map[string]bool{"10.0.0.5:5000/web:1": false, "10.0.0.9:5000/web:1": true} {
		lister, ok := rt.manifestCheckerFor(ctx, image).(imageupdate.HTTPTagLister)
		if !ok || (lister.Client != nil) != public {
			t.Errorf("%s: public-only = %v, want %v", image, lister.Client != nil, public)
		}
	}
}

func TestPreviousReleaseServingNeedsAHealthyRunningContainer(t *testing.T) {
	t.Parallel()
	svc := store.DesiredService{Name: "web", Image: "acme/web:2"}
	for _, tt := range []struct {
		name  string
		state docker.ContainerState
		want  bool
	}{
		{"healthy", docker.ContainerState{Running: true, Health: "healthy"}, true},
		{"starting", docker.ContainerState{Running: true, Health: "starting"}, false},
		{"unhealthy", docker.ContainerState{Running: true, Health: "unhealthy"}, false},
		{"restarting", docker.ContainerState{}, false},
	} {
		tt.state.Name = "web-01234567"
		fake := &fakeExecAppRuntime{listByPrefixResult: []docker.ContainerState{tt.state}}
		rt, _ := newTestRouter(t)
		WithExecRuntime(func(string) (docker.Runtime, error) { return fake, nil })(rt)
		if got := rt.previousReleaseServing(context.Background(), svc); got != tt.want {
			t.Errorf("%s: serving = %v, want %v", tt.name, got, tt.want)
		}
	}
}
