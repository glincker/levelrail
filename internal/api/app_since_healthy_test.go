package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/sincehealthy"
	"github.com/glincker/levelrail/internal/store"
)

func TestSinceHealthyNamesOnlyAndHidesRootSources(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "web:1", Port: 80, Env: map[string]string{"A": "hunter2"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.AddRestartEvent(ctx, store.RestartEvent{ServiceName: "web", Container: "web-a", At: time.Now(), OOMKilled: true}, 10); err != nil {
		t.Fatal(err)
	}
	tok := seedMatrixToken(t, db, "reader", []string{AbilityRead})

	// Registered here until the route joins the shared registry.
	mux := http.NewServeMux()
	rt.registerSinceHealthyRoutes(mux)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/web/since-healthy", nil)
	bearer(tok)(req)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	var out sincehealthy.Result
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("since healthy = %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "hunter2") {
		t.Fatalf("value leaked: %s", rec.Body)
	}
	want := sincehealthy.Note{Source: sincehealthy.SourceDomains, State: sinceHealthyNotPermitted}
	for _, n := range out.Notes {
		if n == want {
			return
		}
	}
	t.Fatalf("notes = %+v, want %+v", out.Notes, want)
}
