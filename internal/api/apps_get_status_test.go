package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// The CLI's "status APP" reads the detail route, so it must carry the status the list shows.
func TestHandleGetApp_StatusMatchesList(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	for name, status := range map[string]reconcile.ConditionStatus{"good": reconcile.ConditionTrue, "bad": reconcile.ConditionFalse} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "img:v1", Replicas: 1}); err != nil {
			t.Fatal(err)
		}
		if err := db.UpsertConditions(ctx, applicationControllerName(name), []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: status, Reason: "Test"}}); err != nil {
			t.Fatal(err)
		}
	}
	get := func(path string, into any) {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, path, ""))
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatalf("%s: %d %v", path, rec.Code, err)
		}
	}
	var list []appListResource
	get("/api/v1/apps", &list)
	want := map[string]string{"good": "success", "bad": "destructive"}
	if len(list) != len(want) {
		t.Fatalf("list = %+v", list)
	}
	for _, item := range list {
		var one struct {
			Status *appStatusSummary `json:"status"`
		}
		get("/api/v1/apps/"+item.Name, &one)
		if one.Status == nil || *one.Status != item.Status || one.Status.Variant != want[item.Name] {
			t.Errorf("%s: detail status = %+v, list status = %+v", item.Name, one.Status, item.Status)
		}
	}
}
