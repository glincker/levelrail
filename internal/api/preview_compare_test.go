package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestComparePreview_NamesNeverValues(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for _, svc := range []store.DesiredService{
		{Name: "web", Image: "web:a", Port: 80, Replicas: 2, Resources: &store.ServiceResources{MemoryBytes: 512, NanoCPUs: 5},
			Env: map[string]string{"SHARED": "live-value", "ONLY_LIVE": "live-value"}, SecretEnv: []store.SecretEnvRef{{Name: "TOKEN"}}},
		{Name: "web-pr-7", Image: "web:b", Port: 80, Replicas: 1,
			Env: map[string]string{"SHARED": "pr-value", "ONLY_PR": "pr-value", "TOKEN": "pr-value"}},
	} {
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SavePreviewEnvironment(ctx, store.PreviewEnvironment{ID: "p7", AppName: "web", PRNumber: 7, PreviewAppID: "web-pr-7", HeadSHA: "abc123", Status: store.PreviewStatusActive}); err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/apps/web/previews/7/compare"
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, path, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("compare = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "-value") {
		t.Fatalf("a value leaked: %s", rec.Body.String())
	}
	var got previewCompareResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := []previewCompareVariable{
		{Name: "ONLY_LIVE", Production: "literal"},
		{Name: "ONLY_PR", Preview: "literal"},
		{Name: "SHARED", Production: "literal", Preview: "literal"},
		{Name: "TOKEN", Production: "secret", Preview: "literal"},
	}
	if !reflect.DeepEqual(got.Variables, want) {
		t.Errorf("variables = %+v", got.Variables)
	}
	if got.Production.MemoryBytes != 512 || got.Production.Replicas != 2 || got.Preview.Replicas != 1 || got.Preview.CommitSHA != "abc123" {
		t.Errorf("sides = %+v", got)
	}
	assertRoutesRequireAuth(t, rt, []routeCase{{http.MethodGet, path}})
}
