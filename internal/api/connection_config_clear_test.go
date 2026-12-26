package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestCloudConnectionExplicitEmptyConfigClears(t *testing.T) {
	rt, db, _ := newCloudRouter(t, true, "", nil)
	cookie := loginTestSession(t, rt, db)
	do := func(method, path, b string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, b))
		return rec
	}
	body := `{"name":"c","provider":"hetzner","auth_method":"secret_ref","credential_ref":"secret://vault/oci#key","config":{"region":"us-ashburn-1"}}`
	if rec := do("POST", cloudConnectionsPath, body); rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	for _, keep := range []string{`{"team_id":"t"}`, `{"config":{}}`, `{"config":{"nope":""}}`} {
		if rec := do("PUT", cloudConnectionsPath+"/c", keep); !strings.Contains(rec.Body.String(), "us-ashburn-1") {
			t.Fatalf("%s dropped config: %d %s", keep, rec.Code, rec.Body.String())
		}
	}
	sent, err := apiclient.CloudConnectionRequest{ClearConfig: true}.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	rec := do("PUT", cloudConnectionsPath+"/c", string(sent))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "us-ashburn-1") || !strings.Contains(rec.Body.String(), "secret://vault/oci#key") {
		t.Fatalf("clear = %d %s", rec.Code, rec.Body.String())
	}
}

func TestSecretConnectionExplicitEmptyConfigIsNotIgnored(t *testing.T) {
	rt, db := newConnRouter(t)
	cookie := loginTestSession(t, rt, db)
	do := func(method, path, b string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, b))
		return rec
	}
	const cred = "clear-canary-51" //nolint:gosec // fixture
	body := `{"name":"v","type":"vault","credential":"` + cred + `","config":{"address":"https://v.example:8200"}}`
	if rec := do("POST", secretConnectionsPath, body); rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	rec := do("PUT", secretConnectionsPath+"/v", `{"credential":"`+cred+`2"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "v.example") || strings.Contains(rec.Body.String(), cred) {
		t.Fatalf("omitted config = %d %s", rec.Code, rec.Body.String())
	}
	// Vault requires an address, so clearing it is refused out loud rather than silently kept.
	rec = do("PUT", secretConnectionsPath+"/v", `{"config":{"address":""},"allowed_prefixes":["a/"]}`)
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), cred) {
		t.Fatalf("explicit clear = %d %s", rec.Code, rec.Body.String())
	}
}
