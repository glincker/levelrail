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

func TestSandboxLostDeleteRepliesAreAudited(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/me":
			_, _ = w.Write([]byte(`{"login":"dana"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/machines/unseen":
			w.WriteHeader(http.StatusBadGateway)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusBadGateway)
		default:
			_, _ = w.Write([]byte(`{"id":"a","state":"running","metadata":{"managed_by":"levelrail"}}`))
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
	root := sandboxTestToken(t, db, "root-d", AbilityRoot)
	for _, path := range []string{"/boxes/a", "/snapshots/sn_1?confirm=sn_1", "/boxes/unseen", "/boxes/unseen/ports/3000"} {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/sandbox/accounts/"+a.ID+path, nil)
		req.Header.Set("Authorization", "Bearer "+root)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("%s = %d %s", path, rec.Code, rec.Body)
		}
	}
	entries, err := db.ListAuditEntries(context.Background(), 20, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, e := range entries {
		if strings.HasPrefix(e.Action, "sandbox.box.") && strings.Contains(e.Detail, `"unseen"`) {
			t.Fatalf("nothing was sent, yet audited: %s %s", e.Action, e.Detail)
		}
		got[e.Action] = got[e.Action] || strings.Contains(e.Detail, `"unconfirmed":true`)
	}
	if !got["sandbox.box.delete"] || !got["sandbox.snapshot.delete"] {
		t.Fatalf("lost deletes not audited: %+v", entries)
	}
}
