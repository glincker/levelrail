package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/sandbox"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func TestSandboxSnapshotRoutesAreRootOnlyAndAudited(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/me":
			_, _ = w.Write([]byte(`{"login":"dana"}`))
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = w.Write([]byte(`{"snapshots":[{"id":"sn_1","name":"base","status":"ready"}]}`))
		}
	}))
	defer provider.Close()
	rt, db := newTestRouter(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rt.sandboxHub = sandbox.NewService(SandboxHubStore(db), secrets.NewManager(db, mk), provider.URL)
	a, err := rt.sandboxHub.AddAccount(context.Background(), "main", sandbox.ProviderInstaBox, "ik_api_test_key_value")
	if err != nil {
		t.Fatal(err)
	}
	root := sandboxTestToken(t, db, "root-s", AbilityRoot)
	do := func(token, method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v1/sandbox/accounts/"+a.ID+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	if rec := do(sandboxTestToken(t, db, "write-s", AbilityWrite), "GET", "/snapshots"); rec.Code != http.StatusForbidden {
		t.Fatalf("non-root list = %d", rec.Code)
	}
	if rec := do(root, "GET", "/snapshots"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"sn_1"`) {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	if rec := do(root, "DELETE", "/snapshots/sn_1"); rec.Code != http.StatusConflict {
		t.Fatalf("unconfirmed delete = %d %s", rec.Code, rec.Body)
	}
	if rec := do(root, "DELETE", "/snapshots/sn_1?confirm=sn_1"); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}
	entries, err := db.ListAuditEntries(context.Background(), 20, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Action == "sandbox.snapshot.delete" {
			return
		}
	}
	t.Fatalf("delete not audited: %+v", entries)
}
