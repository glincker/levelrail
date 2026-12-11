package api

import (
	"net/http"
	"strings"
	"testing"
)

const meUIModePath = "/api/v1/me/preferences/ui-mode"

func TestMeUIMode_OwnOnlyRoundTripAndRemoval(t *testing.T) {
	h := newCodeHarness(t, false)
	own := h.userSession()
	other := accountOtherUser(t, h)

	if rec := h.send(http.MethodGet, meUIModePath, "", "", own); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"mode":null}` {
		t.Fatalf("unset get = %d %s", rec.Code, rec.Body.String())
	}
	// A user_id in the query or body must never select another account.
	rec := h.send(http.MethodPut, meUIModePath+"?user_id=user_other", `{"mode":"homelab","user_id":"user_other"}`, "", own)
	if rec.Code != http.StatusOK {
		t.Fatalf("put = %d %s", rec.Code, rec.Body.String())
	}
	if rec = h.send(http.MethodGet, meUIModePath, "", "", own); !strings.Contains(rec.Body.String(), `"mode":"homelab"`) {
		t.Fatalf("own get = %s", rec.Body.String())
	}
	if rec = h.send(http.MethodGet, meUIModePath, "", "", other); strings.TrimSpace(rec.Body.String()) != `{"mode":null}` {
		t.Fatalf("other user sees %s", rec.Body.String())
	}
	if rec = h.send(http.MethodDelete, meUIModePath, "", "", other); rec.Code != http.StatusOK {
		t.Fatalf("other delete = %d", rec.Code)
	}
	if rec = h.send(http.MethodGet, meUIModePath, "", "", own); !strings.Contains(rec.Body.String(), `"mode":"homelab"`) {
		t.Fatalf("another user's delete removed the override: %s", rec.Body.String())
	}
	if rec = h.send(http.MethodDelete, meUIModePath, "", "", own); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d", rec.Code)
	}
	if rec = h.send(http.MethodGet, meUIModePath, "", "", own); strings.TrimSpace(rec.Body.String()) != `{"mode":null}` {
		t.Fatalf("after removal = %s", rec.Body.String())
	}
	if rec = h.send(http.MethodGet, meUIModePath, "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous = %d", rec.Code)
	}
}

func TestMeUIMode_RejectsUnknownModes(t *testing.T) {
	h := newCodeHarness(t, false)
	own := h.userSession()
	for name, body := range map[string]string{
		"unknown": `{"mode":"datacenter"}`, "empty": `{"mode":""}`, "missing": `{}`, "wrong type": `{"mode":3}`,
		"case": `{"mode":"Laptop"}`,
	} {
		if rec := h.send(http.MethodPut, meUIModePath, body, "", own); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d %s, want 400", name, rec.Code, rec.Body.String())
		}
	}
	for _, m := range []string{"laptop", "homelab", "vps-single", "vps-multi", "team-k8s", "iac", "server", "home", "hybrid", "computer"} {
		if rec := h.send(http.MethodPut, meUIModePath, `{"mode":"`+m+`"}`, "", own); rec.Code != http.StatusOK {
			t.Errorf("%s = %d, want 200", m, rec.Code)
		}
	}
}

func TestMeUIMode_TokenWithoutUserIsRefused(t *testing.T) {
	h := newCodeHarness(t, false)
	plain := seedOwnedToken(t, h, "tok_mode_nouser", "", []string{AbilityRead, AbilityWrite})
	for _, m := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		if rec := serve(h.rt, bearerRequest(m, meUIModePath, `{"mode":"iac"}`, plain)); rec.Code != http.StatusForbidden {
			t.Errorf("%s ownerless token = %d %s", m, rec.Code, rec.Body.String())
		}
	}
}
