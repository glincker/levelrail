package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

type externalImagesDocker struct {
	*externalFakeDocker
	images []docker.ImageRecord
}

func (f externalImagesDocker) ListAllImages(context.Context) ([]docker.ImageRecord, error) {
	return f.images, nil
}

func (f externalImagesDocker) ImageLayerHistory(context.Context, string) ([]docker.ImageLayer, error) {
	return nil, nil
}

func (f externalImagesDocker) RemoveImage(context.Context, string) error {
	return errors.New("an update check must not write")
}

type externalFakeRegistry struct{ calls map[string]int }

func (r externalFakeRegistry) ManifestDigest(_ context.Context, ref string, _ *docker.RegistryAuth) (string, error) {
	r.calls[ref]++
	if strings.HasPrefix(ref, "mysql") {
		return "", errors.New("registry down")
	}
	return "sha256:" + strings.Repeat("b", 64), nil
}

func TestExternalAppReportsImageUpdates(t *testing.T) {
	rt, db, fake, _ := newExternalAppRouter(t)
	fake.states[0].ImageID, fake.states[1].ImageID = "img-web", "img-db"
	runtime := externalImagesDocker{fake, []docker.ImageRecord{
		{ID: "img-web", RepoDigests: []string{"ghost@sha256:" + strings.Repeat("a", 64)}},
		{ID: "img-db", RepoDigests: []string{"mysql@sha256:" + strings.Repeat("a", 64)}},
	}}
	rt.execRuntime = func(string) (docker.Runtime, error) { return runtime, nil }
	registry := externalFakeRegistry{calls: map[string]int{}}
	rt.imageManifests = registry
	cookie := loginTestSession(t, rt, db)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}
	if rec := call(http.MethodPost, "/api/v1/migration/adopt/in-place", `{"apply":true,"name":"blog"}`); rec.Code >= 300 {
		t.Fatalf("claim = %d: %s", rec.Code, rec.Body.String())
	}
	var app externalAppResource
	for range 2 {
		rec := call(http.MethodGet, "/api/v1/external-apps/blog", "")
		if err := json.Unmarshal(rec.Body.Bytes(), &app); err != nil {
			t.Fatal(err)
		}
	}
	if len(app.Containers) != 2 {
		t.Fatalf("containers = %+v", app.Containers)
	}
	web, sql := app.Containers[0].Update, app.Containers[1].Update
	if web == nil || web.Available == nil || !*web.Available || web.LatestDigest == "" || web.CheckedAt == "" {
		t.Errorf("web update = %+v, want available", web)
	}
	if sql == nil || sql.Available != nil || sql.LatestDigest != "" {
		t.Errorf("db update = %+v, want unknown", sql)
	}
	if registry.calls["ghost:5"] != 1 || registry.calls["mysql:8"] != 1 {
		t.Errorf("registry calls = %v, want one each", registry.calls)
	}
}
