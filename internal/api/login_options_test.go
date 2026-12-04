package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLoginOptions_PasskeysAndLocalVM(t *testing.T) {
	for _, tc := range []struct {
		name, port string
		wantVM     bool
	}{
		{"server", "", false},
		{"mac vm", "18880", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("APP_LOCAL_MODE", "")
			t.Setenv("APP_LOCAL_PUBLIC_HTTP_PORT", tc.port)
			rt, _ := newTestRouter(t)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/login-options", nil))
			var body struct {
				Passkeys *bool `json:"passkeys"`
				LocalVM  *bool `json:"local_vm"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Passkeys == nil || *body.Passkeys {
				t.Fatalf("passkeys = %v, want false without a relying party", body.Passkeys)
			}
			if body.LocalVM == nil || *body.LocalVM != tc.wantVM {
				t.Fatalf("local_vm = %v, want %v", body.LocalVM, tc.wantVM)
			}
		})
	}
}
