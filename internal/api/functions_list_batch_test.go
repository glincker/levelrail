package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type functionsBatchApps struct {
	AppStore
	gets int
}

func (f *functionsBatchApps) GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error) {
	f.gets++
	return f.AppStore.GetDesiredService(ctx, name)
}

func TestListFunctionsReadsAppsOnce(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	for _, name := range []string{"fn-a", "fn-b"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx:1", Port: 80, Domains: []string{name + ".example.com"}}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetAppSleepIdle(ctx, name, 15, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := db.SetAppSleepHold(ctx, name, true, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	apps := &functionsBatchApps{AppStore: rt.apps}
	rt.apps = apps

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/functions", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var got functionsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Functions) != 2 || got.Functions[0].Name != "fn-a" || got.Functions[1].URL != "https://fn-b.example.com" {
		t.Fatalf("functions = %+v", got.Functions)
	}
	if apps.gets != 0 {
		t.Fatalf("per app reads = %d, want 0", apps.gets)
	}
}
