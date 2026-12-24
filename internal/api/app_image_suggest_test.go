package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/registrypin"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// suggestRegistry has no tag 1.99; tags answers the tag list request.
func suggestRegistry(t *testing.T, manifest int, tags http.HandlerFunc) (imageupdate.HTTPTagLister, string) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/tags/list") {
			tags(w, r)
			return
		}
		w.WriteHeader(manifest)
	}))
	t.Cleanup(srv.Close)
	return imageupdate.HTTPTagLister{Client: srv.Client()}, strings.TrimPrefix(srv.URL, "https://")
}

func tagList(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }
}

func TestCreateAppWithUnknownTag(t *testing.T) {
	t.Parallel()
	const list = `{"tags":["1.28","1.29","latest"]}`
	for _, tt := range []struct {
		name     string
		manifest int
		tags     http.HandlerFunc
		status   int
		body     string
	}{
		{"wrong version", http.StatusNotFound, tagList(list), http.StatusUnprocessableEntity, "(closest tags: 1.29, 1.28, latest)"},
		{"unknown repository", http.StatusNotFound, http.NotFound, http.StatusUnprocessableEntity, `check the name and tag"`},
		{"slow tag list", http.StatusNotFound, func(_ http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(30 * time.Second):
			}
		}, http.StatusUnprocessableEntity, `check the name and tag"`},
		{"login needed", http.StatusUnauthorized, tagList(list), http.StatusCreated, ""},
		{"rate limited", http.StatusTooManyRequests, tagList(list), http.StatusCreated, ""},
		{"registry down", http.StatusBadGateway, tagList(list), http.StatusCreated, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			lister, host := suggestRegistry(t, tt.manifest, tt.tags)
			rt, db := newTestRouter(t)
			WithImageCheck(lister)(rt)
			cookie := loginTestSession(t, rt, db)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps",
				`{"name":"web","image":"`+host+`/library/nginx:1.99","port":80}`))
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.body) {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			_, err := db.GetDesiredService(context.Background(), "web")
			if saved := err == nil; saved != (tt.status == http.StatusCreated) {
				t.Fatalf("saved = %v, err = %v", saved, err)
			}
		})
	}
}

func TestTagSuggestionsNeedTheCallersGrant(t *testing.T) {
	t.Parallel()
	lister, host := suggestRegistry(t, http.StatusNotFound, tagList(`{"tags":["1.29"]}`))
	rt, db := newTestRouterWithRegistryCredentialSecrets(t, &fakeRegistryCredentialSecretsSetter{resolveValue: "pw"})
	WithImageCheck(lister)(rt)
	if err := db.SaveRegistryCredential(context.Background(), store.RegistryCredential{ID: "rc", Name: "rc", RegistryHost: host, Username: "u"}); err != nil {
		t.Fatal(err)
	}
	stored := store.DesiredService{Image: host + "/team/web:1.99", RegistryCredentialID: "rc"}
	admin := authedRequest(t, loginTestSession(t, rt, db), http.MethodPost, "/", "")
	stranger := httptest.NewRequest(http.MethodPost, "/", nil)
	for _, tt := range []struct {
		name string
		r    *http.Request
		want int
	}{{"granted", admin, 1}, {"no grant", stranger, 0}} {
		if got := rt.closestImageTags(context.Background(), tt.r, stored); len(got) != tt.want {
			t.Errorf("%s: tags = %q, want %d", tt.name, got, tt.want)
		}
	}
	if rt.mayListImageTags(admin, "rc", &docker.RegistryAuth{Bearer: "minted"}) {
		t.Error("a minted token must never list tags")
	}
}

func TestNotFoundRefusesOnlyWhenAuthoritative(t *testing.T) {
	t.Parallel()
	mirrored := registrypin.WithOverride(context.Background(), registrypin.Mirror{Prefix: "mirror.example.com"}, nil)
	anonymous := store.DesiredService{Image: "acme/web:9"}
	private := store.DesiredService{Image: "registry.example.com/web:9"}
	attached := store.DesiredService{Image: private.Image, RegistryCredentialID: "rc"}
	for _, tt := range []struct {
		name     string
		ctx      context.Context
		existing store.DesiredService
		desired  store.DesiredService
		lookup   error
		password error
		match    string
		refused  bool
	}{
		{name: "anonymous on this server", desired: anonymous, refused: true},
		{name: "attached credential that authenticated", desired: attached, refused: true},
		{name: "matching credential that authenticated", desired: private, match: "true", refused: true},
		{name: "login refused", desired: attached, lookup: imageupdate.ErrCredentialsRequired},
		{name: "login not resolved", desired: attached, password: errors.New("locked")},
		{name: "attached credential for another host", desired: store.DesiredService{Image: anonymous.Image, RegistryCredentialID: "rc"}},
		{name: "anonymous although a credential matches the host", desired: private},
		{name: "mirror", ctx: mirrored, desired: anonymous},
		{name: "remote node", existing: store.DesiredService{NodeID: "node-2"}, desired: anonymous},
		{name: "remote replica", existing: store.DesiredService{ReplicaNodes: []string{"", "node-2"}}, desired: anonymous},
		{name: "new app placed remotely", desired: store.DesiredService{Image: anonymous.Image, NodeID: "node-2"}},
	} {
		rt, db := newTestRouterWithRegistryCredentialSecrets(t, &fakeRegistryCredentialSecretsSetter{resolveValue: "pw", resolveErr: tt.password})
		rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return tt.match, tt.match != "" })
		if tt.lookup == nil {
			tt.lookup = imageupdate.ErrImageNotFound
		}
		WithImageCheck(fakeManifests{tt.lookup})(rt)
		if err := db.SaveRegistryCredential(context.Background(), store.RegistryCredential{ID: "rc", Name: "rc", RegistryHost: "registry.example.com", Username: "u"}); err != nil {
			t.Fatal(err)
		}
		if tt.ctx == nil {
			tt.ctx = context.Background()
		}
		warning, found := rt.checkImageExists(tt.ctx, tt.existing, tt.desired)
		if found == tt.refused || (warning != "") == tt.refused {
			t.Errorf("%s: found = %v, warning = %q", tt.name, found, warning)
		}
	}
}

func TestCreateAppReportsAnUnverifiedImage(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	WithImageCheck(fakeManifests{imageupdate.ErrImageNotFound})(rt)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveRegistryCredential(context.Background(), store.RegistryCredential{ID: "rc", Name: "rc", RegistryHost: "registry.example.com", Username: "u"}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps", `{"name":"web","image":"registry.example.com/web:9","port":80}`))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "could not be verified") {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestUpdateOfATeamAppSendsNoInstanceLogin(t *testing.T) {
	t.Parallel()
	var sent []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = append(sent, r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "https://")
	rt, db := newTestRouterWithRegistryCredentialSecrets(t, &fakeRegistryCredentialSecretsSetter{resolveValue: "pw"})
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "true", true })
	WithImageCheck(imageupdate.HTTPTagLister{Client: srv.Client()})(rt)
	ctx := context.Background()
	at := "2026-10-01T00:00:00Z"
	for _, err := range []error{
		db.SaveOrganization(ctx, store.Organization{ID: "team-a", Name: "a", CreatedAt: at}),
		db.SaveProject(ctx, store.Project{ID: "proj-a", Name: "a", CreatedAt: at}),
		db.SetProjectOrganization(ctx, "proj-a", "team-a"),
		db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: host + "/web:1", Port: 3000}),
		db.UpdateServiceProject(ctx, "web", "proj-a"),
		db.SaveRegistryCredential(ctx, store.RegistryCredential{ID: "rc", Name: "rc", RegistryHost: host, Username: "u"}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if team, err := db.GetProjectOrganizationID(ctx, "proj-a"); err != nil || team != "team-a" {
		t.Fatalf("team = %q, %v", team, err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, loginTestSession(t, rt, db), http.MethodPut, "/api/v1/apps/web", `{"image":"`+host+`/web:2","port":3000}`))
	if rec.Code != http.StatusOK || len(sent) == 0 {
		t.Fatalf("status = %d, lookups = %d, body = %s", rec.Code, len(sent), rec.Body.String())
	}
	for _, header := range sent {
		if header != "" {
			t.Fatal("an Authorization header reached the registry")
		}
	}
}
