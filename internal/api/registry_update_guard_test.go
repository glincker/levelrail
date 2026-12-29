package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestRegistryUpdateKeepsPasswordOnItsOrigin(t *testing.T) {
	t.Parallel()
	secrets := newFakeGitConnSecrets()
	rt, db := newGitConnTestRouter(t, secrets, WithRegistryCredentialSecrets(secrets))
	root := testAdminTokenFor(t, db)
	conn := seedPATConn(t, db, secrets)

	rec := bindingsDo(t, rt, http.MethodPost, "/api/v1/registry-credentials", root,
		`{"name":"ghcr","registry_host":"ghcr.io","use_connection":"`+conn.ID+`"}`)
	var created registryCredentialResource
	bindingsMust(t, json.Unmarshal(rec.Body.Bytes(), &created))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	path := "/api/v1/registry-credentials/" + created.ID
	ns := store.RegistryCredentialSecretsKey(created.ID)

	for _, host := range []string{"registry.example.com", "http://ghcr.io", "ghcr.io:8443"} {
		body := `{"name":"ghcr","registry_host":"` + host + `","username":"octocat"}`
		if rec := bindingsDo(t, rt, http.MethodPut, path, root, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s without password = %d, want 400", host, rec.Code)
		}
	}

	rt.syncLentRegistryTokens(t.Context(), conn.ID, "rotated")
	if got, err := secrets.Resolve(t.Context(), ns, "password"); err != nil || got != "rotated" {
		t.Errorf("after rotate password = %q %v", got, err)
	}
	if note := rt.lentRegistryNote(t.Context(), conn.ID); !strings.Contains(note, "ghcr") {
		t.Errorf("disconnect note = %q", note)
	}

	if rec := bindingsDo(t, rt, http.MethodPut, path, root, `{"name":"ghcr","registry_host":"ghcr.io","username":"bot","password":"typed"}`); rec.Code != http.StatusOK {
		t.Fatalf("typed password = %d %s", rec.Code, rec.Body.String())
	}
	rt.syncLentRegistryTokens(t.Context(), conn.ID, "rotated-again")
	if got, err := secrets.Resolve(t.Context(), ns, "password"); err != nil || got != "typed" {
		t.Errorf("typed password overwritten: %q %v", got, err)
	}
}
