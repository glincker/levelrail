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

// headResolver resolves over real HTTP, so the test sees what leaves the process.
type headResolver struct{ lister imageupdate.HTTPTagLister }

func (h headResolver) ResolveImage(ctx context.Context, ref string, auth *docker.RegistryAuth, _ bool) (docker.ResolvedImage, error) {
	d, err := h.lister.ManifestDigest(ctx, ref, auth)
	return docker.ResolvedImage{Ref: ref, Digest: d, Source: docker.ImageSourceRegistry}, err
}

func TestDeployNeverSendsLoginToAnotherRegistry(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, route, body string
		ownHost, withAuth bool
	}{
		{"deploy foreign image", "/api/v1/apps/web/deploys", `{"image":"%s/x:1"}`, false, false},
		{"canary foreign image", "/api/v1/apps/web/canary", `{"image":"%s/x:1","weight":10}`, false, false},
		{"deploy own registry", "/api/v1/apps/web/deploys", `{"image":"%s/x:1"}`, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var requests, withAuth int
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if r.Header.Get("Authorization") != "" {
					withAuth++
				}
				w.Header().Set("Docker-Content-Digest", "sha256:"+strings.Repeat("a", 64))
			}))
			defer srv.Close()
			host := strings.TrimPrefix(srv.URL, "https://")
			credentialHost := "registry.example.com"
			if tt.ownHost {
				credentialHost = host
			}

			rt, db := newTestRouterWithRegistryCredentialSecrets(t, &fakeRegistryCredentialSecretsSetter{resolveValue: "pw"})
			rt.imageResolver = headResolver{imageupdate.HTTPTagLister{Client: srv.Client()}}
			cookie := loginTestSession(t, rt, db)
			ctx := context.Background()
			if err := db.SaveRegistryCredential(ctx, store.RegistryCredential{ID: "rc", Name: "rc", RegistryHost: credentialHost, Username: "u"}); err != nil {
				t.Fatal(err)
			}
			if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: credentialHost + "/web:1", Port: 80, RegistryCredentialID: "rc"}); err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, tt.route, strings.Replace(tt.body, "%s", host, 1)))
			if requests == 0 || (withAuth > 0) != tt.withAuth {
				t.Fatalf("status %d, requests=%d with auth=%d, body %s", rec.Code, requests, withAuth, rec.Body.String())
			}
		})
	}
}
