package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// lastPasskeyHarness is an account with one passkey, an authenticator app and no password.
func lastPasskeyHarness(t *testing.T) (h *mfaHarness, id string) {
	t.Helper()
	h = newMFAHarness(t)
	h.enrollTOTP()
	h.registerPasskey("laptop")
	h.setPasswordHash(nil)
	var rows []passkeyResource
	if err := json.Unmarshal(h.do(http.MethodGet, "/api/v1/auth/passkeys", "").Body.Bytes(), &rows); err != nil || len(rows) != 1 {
		t.Fatalf("passkeys = %+v, %v", rows, err)
	}
	return h, rows[0].ID
}

func (h *mfaHarness) setPasswordHash(hash *string) {
	h.t.Helper()
	if _, err := h.db.ExecContext(context.Background(), `UPDATE users SET password_hash = ? WHERE id = ?`, hash, h.userID); err != nil {
		h.t.Fatal(err)
	}
}

func (h *mfaHarness) passkeysLeft() int {
	h.t.Helper()
	rows, err := h.rt.accountPasskeys(context.Background(), h.userID)
	if err != nil {
		h.t.Fatal(err)
	}
	return len(rows)
}

func TestWouldLockOut_LastPasskey(t *testing.T) {
	h, id := lastPasskeyHarness(t)
	ctx := context.Background()
	if err := h.db.SaveOAuthIdentity(ctx, store.OAuthIdentity{ID: "oi_1", UserID: h.userID, Provider: store.OAuthProviderGoogle, ProviderUserID: "g-1", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	hash := "stored-hash"
	tests := []struct {
		name                                  string
		password, provider, oauth, sso, plain bool
		want                                  bool
	}{
		{name: "authenticator only", want: true},
		{name: "password", password: true, want: false},
		{name: "enabled provider", provider: true, oauth: true, want: false},
		{name: "disabled provider", oauth: true, want: true},
		{name: "enabled provider while provider sign-in is off", provider: true, want: true},
		{name: "password blocked by single sign-on", password: true, sso: true, plain: true, want: true},
		{name: "root keeps the password under single sign-on", password: true, sso: true, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h.setPasswordHash(nil)
			if tt.password {
				h.setPasswordHash(&hash)
			}
			h.rt.authLibOAuth = nil
			if tt.oauth {
				activateOAuthForTest(h.rt)
			}
			if err := h.db.UpdateOAuthProviderSettings(ctx, store.OAuthProviderSettings{Provider: store.OAuthProviderGoogle, Enabled: tt.provider, ClientID: "id"}); err != nil {
				t.Fatal(err)
			}
			if err := h.db.SetSSOEnforce(ctx, tt.sso, time.Now()); err != nil {
				t.Fatal(err)
			}
			abilities := []string{AbilityRoot}
			if tt.plain {
				abilities = []string{AbilityRead}
			}
			if err := h.db.UpdateUserAbilities(ctx, h.userID, abilities); err != nil {
				t.Fatal(err)
			}
			got, err := h.rt.mfaLib.wouldLockOut(httptest.NewRequest(http.MethodDelete, "/", nil), h.userID, id)
			if err != nil || got != tt.want {
				t.Fatalf("wouldLockOut = %v, %v, want %v", got, err, tt.want)
			}
		})
	}
}

func TestDeletePasskey_LastSignInMethod(t *testing.T) {
	h, id := lastPasskeyHarness(t)
	path := "/api/v1/auth/passkeys/" + id
	rec := h.do(http.MethodDelete, path, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), codeLastSignInMethod) || h.passkeysLeft() != 1 {
		t.Fatalf("authenticator only: %d %s, want 409 and the passkey kept", rec.Code, rec.Body.String())
	}
	hash := "stored-hash"
	h.setPasswordHash(&hash)
	if rec := h.do(http.MethodDelete, path, ""); rec.Code != http.StatusNoContent || h.passkeysLeft() != 0 {
		t.Fatalf("with a password: %d %s, want 204", rec.Code, rec.Body.String())
	}
}

type failingIdentityList struct{ OAuthIdentityStore }

func (failingIdentityList) ListOAuthIdentitiesForUser(context.Context, string) ([]store.OAuthIdentity, error) {
	return nil, errors.New("list failed")
}

func TestDeletePasskey_UnreadableSignInMethodsRefuse(t *testing.T) {
	h, id := lastPasskeyHarness(t)
	hash := "stored-hash"
	h.setPasswordHash(&hash)
	h.rt.oauthIdentities = failingIdentityList{h.rt.oauthIdentities}
	if rec := h.do(http.MethodDelete, "/api/v1/auth/passkeys/"+id, ""); rec.Code != http.StatusInternalServerError || h.passkeysLeft() != 1 {
		t.Fatalf("read error: %d %s, want 500 and the passkey kept", rec.Code, rec.Body.String())
	}
}

func TestPasskeyResourceFromLibResolvesProvider(t *testing.T) {
	t.Parallel()
	synced := true
	got := passkeyResourceFromLib(authengineTestPasskey("fbfc3007-154e-4ecc-8c0b-6e020557d7bd", &synced))
	if got.ProviderKey != "apple" || got.ProviderName != "iCloud Keychain" || got.Synced == nil || !*got.Synced {
		t.Fatalf("unexpected resource: %+v", got)
	}
	unknown := passkeyResourceFromLib(authengineTestPasskey("", nil))
	if unknown.ProviderKey != "unknown" || unknown.ProviderName != "" || unknown.Synced != nil {
		t.Fatalf("unexpected unknown resource: %+v", unknown)
	}
}
