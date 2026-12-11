package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

type adoptFolderDocker struct {
	docker.Runtime
	state           string
	ensured         *[]string
	existing, owned string
}

func (f adoptFolderDocker) InspectHostContainers(context.Context, func(string, string) bool) ([]docker.HostContainer, error) {
	return []docker.HostContainer{{ID: "a", ComposeProject: "blog", State: f.state}}, nil
}

func (f adoptFolderDocker) VolumeExists(_ context.Context, name string) (bool, error) {
	return name == f.existing, nil
}

func (f adoptFolderDocker) VolumeOwnedByPlatform(_ context.Context, name string) (bool, error) {
	return name == f.owned, nil
}

func (f adoptFolderDocker) EnsureVolume(_ context.Context, name string) error {
	*f.ensured = append(*f.ensured, name)
	return nil
}

func TestAdoptFolderApply(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "blog")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"compose.yaml": "services:\n  web:\n    image: nginx:1.27\n    env_file: web.env\n    volumes: [data:/data]\nvolumes:\n  data:\n",
		"web.env":      "API_TOKEN=hunter2hunter2\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	fake := adoptFolderDocker{state: "running", ensured: &[]string{}}
	rt.execRuntime = func(string) (docker.Runtime, error) { return fake, nil }

	apply := func(confirm bool) *httptest.ResponseRecorder {
		body, err := json.Marshal(adoptFolderApplyRequest{Path: root, Project: dir, Confirm: confirm})
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/migration/adopt/folders/apply", string(body)))
		return rec
	}

	if rec := apply(false); rec.Code != http.StatusBadRequest {
		t.Fatalf("without confirm: %d %s", rec.Code, rec.Body)
	}
	if rec := apply(true); rec.Code != http.StatusConflict {
		t.Fatalf("running source: %d %s", rec.Code, rec.Body)
	}
	fake.state = "exited"
	for _, guard := range [][2]string{{"app-blog-web-data", ""}, {"", "blog_data"}} {
		fake.existing, fake.owned = guard[0], guard[1]
		if rec := apply(true); rec.Code != http.StatusConflict {
			t.Fatalf("existing or owned volume %v: %d %s", guard, rec.Code, rec.Body)
		}
	}
	fake.existing, fake.owned = "", ""
	rec := apply(true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "hunter2") {
		t.Fatalf("env value in response: %s", rec.Body)
	}
	svc, err := db.GetDesiredService(context.Background(), "blog-web")
	if err != nil {
		t.Fatal(err)
	}
	if svc.Env["API_TOKEN"] != "hunter2hunter2" || !svc.Suspended {
		t.Fatalf("env carried=%t suspended=%t", svc.Env["API_TOKEN"] != "", svc.Suspended)
	}
	if rec := apply(true); rec.Code != http.StatusConflict {
		t.Fatalf("second apply must not overwrite: %d %s", rec.Code, rec.Body)
	}
}
