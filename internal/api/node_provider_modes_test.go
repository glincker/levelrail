package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/store"
)

//nolint:unparam // one fixture name keeps the call sites short
func modesRecord(name string) plugin.Record {
	rec := pluginRecordFor(name, plugin.StateEnabled, 1)
	rec.Manifest = strings.Replace(registryManifest(name, 1),
		"credential_fields:\n  - {name: secret_key, label: Secret key, secret: true, required: true}\n  - {name: project, label: Project}\n",
		"credential_modes:\n"+
			"  - id: ram-user\n    label: RAM user\n    recommended: true\n    docs_url: https://docs.example-cloud.test/ram\n    fields:\n      - {name: access_key, label: Key, required: true}\n      - {name: secret_key, label: Secret, secret: true, required: true}\n"+
			"  - id: sts-role\n    label: STS role\n    fields:\n      - {name: role_arn, label: Role, required: true}\n", 1)
	return rec
}

func connectBody(t *testing.T, rt *Router, cookie *http.Cookie, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/node-providers", body))
	return rec
}

//nolint:unparam // one provider id is used
func storedFor(t *testing.T, s *fakeNodeProviderSecrets, id string) map[string]string {
	t.Helper()
	raw, err := s.Resolve(context.Background(), store.NodeProviderSecretsKey(id), store.NodeProviderTokenEnvKey)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPluginConnectValidatesOnlyTheChosenMode(t *testing.T) {
	rt, _, _, _, secrets, cookie := registryFixture(t, modesRecord("scaleway"))
	cases := []struct {
		name, body string
		code       int
	}{
		{"field of another mode", `{"provider":"scaleway","mode":"ram-user","credentials":{"access_key":"a","secret_key":"s","role_arn":"x"}}`, 400},
		{"blank field of another mode is dropped", `{"provider":"scaleway","mode":"ram-user","credentials":{"access_key":"a","secret_key":"s","role_arn":""}}`, 200},
		{"unknown mode", `{"provider":"scaleway","mode":"nope","credentials":{"role_arn":"x"}}`, 400},
		{"required missing", `{"provider":"scaleway","mode":"sts-role","credentials":{}}`, 400},
		{"required missing ram", `{"provider":"scaleway","mode":"ram-user","credentials":{"access_key":"a"}}`, 400},
		{"sts ok", `{"provider":"scaleway","mode":"sts-role","credentials":{"role_arn":"acs:ram::1:role/x"}}`, 200},
	}
	for _, c := range cases {
		if rec := connectBody(t, rt, cookie, c.body); rec.Code != c.code {
			t.Fatalf("%s: status %d body %s", c.name, rec.Code, rec.Body.String())
		}
	}
	if got := storedFor(t, secrets, "scaleway"); got["mode"] != "sts-role" || got["role_arn"] == "" || len(got) != 2 {
		t.Fatalf("stored credential: %v", got)
	}
}

func TestPluginConnectDefaultsToRecommendedAndSendsModeToPlugin(t *testing.T) {
	rt, _, _, prov, secrets, cookie := registryFixture(t, modesRecord("scaleway"))
	rec := connectBody(t, rt, cookie, `{"provider":"scaleway","verify":true,"credentials":{"access_key":"AK","secret_key":"SK-secret"}}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "SK-secret") {
		t.Fatalf("connect: %d %s", rec.Code, rec.Body.String())
	}
	if len(prov.seenCreds) != 1 {
		t.Fatalf("verify calls: %v", prov.seenCreds)
	}
	var sent map[string]string
	if err := json.Unmarshal([]byte(prov.seenCreds[0]), &sent); err != nil || sent["mode"] != "ram-user" || sent["access_key"] != "AK" {
		t.Fatalf("per call credential must carry mode: %v %v", sent, err)
	}
	if storedFor(t, secrets, "scaleway")["mode"] != "ram-user" {
		t.Fatal("recommended mode must be stored")
	}
	var res nodeProviderResource
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.CredentialMode != "ram-user" || len(res.CredentialModes) != 2 {
		t.Fatalf("connect response modes: %+v %v", res, err)
	}
}

func TestPluginConnectSeveralModesWithoutRecommendedNeedsChoice(t *testing.T) {
	rec := modesRecord("scaleway")
	rec.Manifest = strings.Replace(rec.Manifest, "    recommended: true\n", "", 1)
	rt, _, _, _, _, cookie := registryFixture(t, rec)
	out := connectBody(t, rt, cookie, `{"provider":"scaleway","credentials":{"role_arn":"x"}}`)
	if out.Code != http.StatusBadRequest || !strings.Contains(out.Body.String(), "mode is required") {
		t.Fatalf("got %d %s", out.Code, out.Body.String())
	}
}

func TestPluginFieldsOnlyManifestIsOneDefaultMode(t *testing.T) {
	rt, _, _, prov, secrets, cookie := registryFixture(t, pluginRecordFor("scaleway", plugin.StateEnabled, 1))
	rec := connectBody(t, rt, cookie, `{"provider":"scaleway","verify":true,"credentials":{"secret_key":"s3","project":"p"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("connect: %d %s", rec.Code, rec.Body.String())
	}
	var sent map[string]string
	if err := json.Unmarshal([]byte(prov.seenCreds[0]), &sent); err != nil || sent["mode"] != "default" || sent["secret_key"] != "s3" {
		t.Fatalf("sent %v %v", sent, err)
	}
	list := httptest.NewRecorder()
	rt.Handler().ServeHTTP(list, authedRequest(t, cookie, http.MethodGet, "/api/v1/node-providers", ""))
	var all []nodeProviderResource
	if err := json.Unmarshal(list.Body.Bytes(), &all); err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		switch {
		case p.ID == "scaleway":
			if len(p.CredentialModes) != 1 || p.CredentialModes[0].ID != "default" || p.CredentialMode != "default" {
				t.Fatalf("scaleway modes: %+v", p)
			}
		case p.Source == providerSourceBuiltin:
			if p.CredentialModes == nil || len(p.CredentialModes) != 0 {
				t.Fatalf("built in %s must list an empty modes array: %#v", p.ID, p.CredentialModes)
			}
		}
	}
	// A credential stored before modes existed reads as the default mode.
	storePluginCredential(t, secrets, "scaleway", `{"secret_key":"old"}`)
	hub := httptest.NewRecorder()
	rt.Handler().ServeHTTP(hub, authedRequest(t, cookie, http.MethodGet, "/api/v1/node-providers/scaleway/hub", ""))
	var h struct {
		Provider struct {
			Modes []plugin.CredentialMode `json:"credential_modes"`
			Mode  string                  `json:"credential_mode"`
		} `json:"provider"`
	}
	if err := json.Unmarshal(hub.Body.Bytes(), &h); err != nil || h.Provider.Mode != "default" || len(h.Provider.Modes) != 1 {
		t.Fatalf("hub provider block: %s %v", hub.Body.String(), err)
	}
}

func TestPluginModeSwitchKeepsOldCredentialOnFailedValidation(t *testing.T) {
	rt, _, _, prov, secrets, cookie := registryFixture(t, modesRecord("scaleway"))
	if rec := connectBody(t, rt, cookie, `{"provider":"scaleway","mode":"ram-user","credentials":{"access_key":"AK","secret_key":"SK"}}`); rec.Code != 200 {
		t.Fatalf("first connect: %d", rec.Code)
	}
	if rec := connectBody(t, rt, cookie, `{"provider":"scaleway","mode":"sts-role","credentials":{}}`); rec.Code != 400 {
		t.Fatalf("invalid switch must be refused: %d", rec.Code)
	}
	prov.validOK = false
	if rec := connectBody(t, rt, cookie, `{"provider":"scaleway","mode":"sts-role","verify":true,"credentials":{"role_arn":"r"}}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("refused verify: %d", rec.Code)
	}
	if got := storedFor(t, secrets, "scaleway"); got["mode"] != "ram-user" || got["secret_key"] != "SK" {
		t.Fatalf("a failed switch must keep the old credential: %v", got)
	}
	prov.validOK = true
	if rec := connectBody(t, rt, cookie, `{"provider":"scaleway","mode":"sts-role","verify":true,"credentials":{"role_arn":"r"}}`); rec.Code != 200 {
		t.Fatalf("switch: %d", rec.Code)
	}
	if got := storedFor(t, secrets, "scaleway"); got["mode"] != "sts-role" || got["secret_key"] != "" {
		t.Fatalf("a switch must replace the whole credential: %v", got)
	}
}

func TestPluginConnectAuditHasModeNeverValues(t *testing.T) {
	rt, db, _, _, _, cookie := registryFixture(t, modesRecord("scaleway"))
	if rec := connectBody(t, rt, cookie, `{"provider":"scaleway","mode":"ram-user","credentials":{"access_key":"AK-visible-no","secret_key":"TOP-SECRET-VALUE"}}`); rec.Code != 200 {
		t.Fatalf("connect: %d", rec.Code)
	}
	rows, err := db.ListAuditEntries(context.Background(), 20, nil, store.AuditEntryFilter{Method: http.MethodPost, Path: "/api/v1/node-providers"})
	if err != nil || len(rows) == 0 {
		t.Fatalf("audit rows: %v %d", err, len(rows))
	}
	raw, _ := json.Marshal(rows)
	if !strings.Contains(rows[0].Detail, `"credential_mode":"ram-user"`) {
		t.Fatalf("audit detail: %q", rows[0].Detail)
	}
	if strings.Contains(string(raw), "TOP-SECRET-VALUE") || strings.Contains(string(raw), "AK-visible-no") {
		t.Fatal("audit must never hold credential values")
	}
}
