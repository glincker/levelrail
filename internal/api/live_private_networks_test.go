package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/dataexport"
	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestPrivateNetworkSettingsApplyLive(t *testing.T) {
	t.Setenv(dataexport.AllowPrivateEnv, "false")
	t.Setenv("APP_NOTIFY_ALLOW_PRIVATE_NETWORKS", "false")
	t.Setenv(platformimport.AllowPrivateEnv, "true")
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	// The first login bakes its admin through another router, which takes over the process-wide source.
	rt.attachPrivateNetworkSource()
	put := func(key, body string) int {
		return serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/settings/runtime/"+key, body)).Code
	}
	const target = "http://10.1.2.3:3100"
	if dataexport.ValidateHTTPEndpoint(t.Context(), target) == nil {
		t.Fatal("a private export target must be refused by default")
	}
	if code := put(runtimesettings.KeyExportAllowPrivate, `{"value":true}`); code != http.StatusBadRequest {
		t.Fatalf("unconfirmed opt-in = %d, want 400", code)
	}
	if code := put(runtimesettings.KeyExportAllowPrivate, `{"value":true,"confirm_weakening":true}`); code != http.StatusOK {
		t.Fatalf("confirmed opt-in = %d", code)
	}
	if err := dataexport.ValidateHTTPEndpoint(t.Context(), target); err != nil {
		t.Fatalf("saved opt-in did not apply: %v", err)
	}
	req := platformImportRequest{}
	if err := json.Unmarshal([]byte(`{"allow_private":true}`), &req); err != nil {
		t.Fatal(err)
	}
	if _, err := platformImportPolicy(req); err != nil {
		t.Fatalf("env seed must allow the import: %v", err)
	}
	if code := put(runtimesettings.KeyImportAllowPrivate, `{"value":false}`); code != http.StatusOK {
		t.Fatalf("turn off = %d", code)
	}
	if _, err := platformImportPolicy(req); err == nil {
		t.Fatal("a saved off value must win over the env seed")
	}
}
