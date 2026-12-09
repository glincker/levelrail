package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPasswordLoginPasskeyOffer(t *testing.T) {
	tests := []struct {
		name      string
		gate      bool
		scope     string
		wantOffer bool
	}{
		{"password only scope", true, approvalScopePasswordOnly, false},
		{"all methods scope", true, approvalScopeAllMethods, true},
		{"approval off", false, approvalScopeAllMethods, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newCodeHarness(t, tt.gate)
			scope := tt.scope
			if err := h.db.SaveSecurityPolicy(context.Background(), store.SecurityPolicy{ApprovalScope: &scope, UpdatedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
			rec := h.passwordLogin()
			var resp loginResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || rec.Code != http.StatusOK || resp.Email == "" {
				t.Fatalf("login = %d %s", rec.Code, rec.Body.String())
			}
			if resp.PasskeyOffer != tt.wantOffer {
				t.Fatalf("passkey_offer = %v, want %v", resp.PasskeyOffer, tt.wantOffer)
			}
		})
	}
}
