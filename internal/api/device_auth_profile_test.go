package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestDeviceApprovalAccess(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, body string
		want       []string
		absent     []string
	}{
		{"default is full without root", "", []string{AbilityRead, AbilityDeploy, AbilityWrite}, []string{AbilityRoot}},
		{"approver lowers to deploy", `{"profile":"deploy"}`, []string{AbilityRead, AbilityDeploy}, []string{AbilityRoot, AbilityWrite}},
		{"approver lowers to read", `{"profile":"read"}`, []string{AbilityRead}, []string{AbilityRoot, AbilityDeploy, AbilityWrite}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			started := startDeviceAuth(t, rt, "laptop")

			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/auth/device/"+started.UserCode+"/approve", tc.body))
			if rec.Code != http.StatusNoContent {
				t.Fatalf("approve status = %d, body = %s", rec.Code, rec.Body)
			}
			var granted createTokenResponse
			if err := json.Unmarshal(pollDeviceToken(t, rt, started.DeviceCode).Body.Bytes(), &granted); err != nil {
				t.Fatal(err)
			}
			for _, a := range tc.want {
				if !slices.Contains(granted.Abilities, a) {
					t.Errorf("abilities = %v, missing %s", granted.Abilities, a)
				}
			}
			for _, a := range tc.absent {
				if slices.Contains(granted.Abilities, a) {
					t.Errorf("abilities = %v, must not hold %s", granted.Abilities, a)
				}
			}
		})
	}
}

func TestDeviceApprovalRejectsUnknownProfile(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	started := startDeviceAuth(t, rt, "laptop")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/auth/device/"+started.UserCode+"/approve", `{"profile":"root"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
}

func TestDeviceApprovalRejectsMisspelledField(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	started := startDeviceAuth(t, rt, "laptop")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/auth/device/"+started.UserCode+"/approve", `{"profil":"read"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
}
