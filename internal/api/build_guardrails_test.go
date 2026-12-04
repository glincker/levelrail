package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/store"
)

func TestAppCommittedMB(t *testing.T) {
	svc := func(name string, mb int64, replicas int) store.DesiredService {
		s := store.DesiredService{Name: name, Replicas: replicas}
		if mb > 0 {
			s.Resources = &store.ServiceResources{MemoryBytes: mb << 20}
		}
		return s
	}
	got := appsCommittedMB([]store.DesiredService{
		svc("limit-wins", 512, 2), svc("use-wins", 256, 1), svc("unknown", 0, 1),
	}, map[string]int{"limit-wins": 100, "use-wins": 900}, 128)
	if got != 1024+900+128 {
		t.Fatalf("committed = %d", got)
	}
}

func TestBuildGuardrails(t *testing.T) {
	t.Setenv(build.EnvBuildTimeout, "")
	t.Setenv(build.EnvBuildMaxConcurrent, "")
	t.Setenv(build.EnvBuildMemoryMB, "")
	t.Setenv(build.EnvBuildCPUMillis, "")
	prev := guardrailHost
	guardrailHost = func() (int, int) { return 2, 4096 }
	t.Cleanup(func() { guardrailHost = prev })

	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithBuildPerformance(db))
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000, Resources: &store.ServiceResources{MemoryBytes: 1 << 30}}); err != nil {
		t.Fatal(err)
	}
	do := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		rt.Handler().ServeHTTP(w, authedRequest(t, cookie, method, path, body))
		return w
	}
	read := func() buildGuardrailsResponse {
		w := do(http.MethodGet, "/api/v1/build-guardrails", "")
		if w.Code != http.StatusOK {
			t.Fatalf("guardrails %d: %s", w.Code, w.Body)
		}
		var out buildGuardrailsResponse
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Nodes) != 1 {
			t.Fatalf("nodes = %+v", out.Nodes)
		}
		return out
	}

	n := read().Nodes[0]
	if !n.Local || n.Tier != "small" || n.Capacity.AppsMB != 1024 || n.Envelope.MaxConcurrent != 1 || n.Ceilings.TimeoutSeconds != 86400 {
		t.Fatalf("node = %+v", n)
	}
	// 60 percent of 4 GiB does not fit next to the app and reserve on this host.
	if n.Effective.MemoryMB <= n.Capacity.PoolMB || n.Level != "danger" {
		t.Fatalf("level = %s, effective %+v, capacity %+v", n.Level, n.Effective, n.Capacity)
	}

	if w := do(http.MethodPut, "/api/v1/build-limits", `{"memory_mb":1024,"timeout_seconds":600}`); w.Code != http.StatusOK {
		t.Fatalf("set %d: %s", w.Code, w.Body)
	}
	if out := read(); out.Level != "custom" || out.Nodes[0].Effective.MemoryMB != 1024 {
		t.Fatalf("custom = %+v", out)
	}
	if w := do(http.MethodPut, "/api/v1/build-limits", `{"memory_mb":0}`); w.Code != http.StatusOK {
		t.Fatalf("unlimited %d: %s", w.Code, w.Body)
	}
	if out := read(); out.Level != "danger" {
		t.Fatalf("unlimited = %+v", out)
	}
}
