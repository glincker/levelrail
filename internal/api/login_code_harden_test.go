package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// pendingCode asks for a code and reads its plaintext straight from memory.
func (h *codeHarness) pendingCode() (id, code string, binding *http.Cookie) {
	h.t.Helper()
	_, binding = h.requestCode(codeTestEmail)
	codes, err := h.db.ListLiveLoginCodesForUser(context.Background(), h.user.ID, time.Now())
	if err != nil || len(codes) == 0 {
		h.t.Fatalf("no live code: %v", err)
	}
	plain, ok := h.rt.codeLogin.lookup(codes[0].ID, h.user.ID, time.Now())
	if !ok {
		h.t.Fatal("no plaintext code held")
	}
	return codes[0].ID, formatLoginCode(plain), binding
}

func TestLoginCodeRedeem_WaitsForApprovalAndNeverTrusts(t *testing.T) {
	h := newCodeHarness(t, true)
	session := h.userSession()
	_, code, binding := h.pendingCode()

	rec := h.redeem(code, binding)
	id, waiting := h.pendingApproval(rec)
	if !strings.HasPrefix(id, codeApprovalPrefix) || responseCookie(rec, trustedCookie) != nil {
		t.Fatalf("approval id %q, trusted cookie %v", id, responseCookie(rec, trustedCookie))
	}
	if got := h.approve(id, session); got.Code != http.StatusNoContent {
		t.Fatalf("approve = %d %s", got.Code, got.Body.String())
	}
	out, polled := h.poll(waiting)
	if out.Status != approvalPollApproved || responseCookie(polled, sessionCookieName) == nil {
		t.Fatalf("poll = %q %s", out.Status, polled.Body.String())
	}
	if responseCookie(polled, trustedCookie) != nil {
		t.Fatal("a code sign-in must not trust the browser, even once approved")
	}
}

func TestLoginCodeRedeem_WithNobodyToAskStillNeverTrusts(t *testing.T) {
	h := newCodeHarness(t, true)
	_, code, binding := h.pendingCode()
	rec := h.redeem(code, binding)
	if rec.Code != http.StatusOK || responseCookie(rec, sessionCookieName) == nil {
		t.Fatalf("redeem = %d %s", rec.Code, rec.Body.String())
	}
	if responseCookie(rec, trustedCookie) != nil {
		t.Fatal("a code sign-in must not trust the browser")
	}
}

func TestMFAPending_CodeSignInNeverRemembersBrowser(t *testing.T) {
	s := newMFAPendingStore()
	plain, err := s.create("u")
	if err != nil {
		t.Fatal(err)
	}
	fromCode, err := s.createForCode("u")
	if err != nil {
		t.Fatal(err)
	}
	if s.noTrust(plain) || !s.noTrust(fromCode) {
		t.Fatalf("noTrust = %t, %t, want false, true", s.noTrust(plain), s.noTrust(fromCode))
	}
}

func TestDenyLoginCode(t *testing.T) {
	h := newCodeHarness(t, false)
	session := h.userSession()
	id, code, binding := h.pendingCode()
	path := "/api/v1/auth/sign-in-requests/codes/" + id + "/deny"

	admin, err := h.db.GetUserByEmail(context.Background(), testAdminUsername)
	if err != nil {
		t.Fatal(err)
	}
	if rec := h.send(http.MethodPost, path, "", "", sessionCookieForTest(t, h.rt, admin.ID)); rec.Code != http.StatusNotFound {
		t.Fatalf("deny by another account = %d, want 404", rec.Code)
	}
	if rec := h.send(http.MethodPost, path, "", "", session); rec.Code != http.StatusNoContent {
		t.Fatalf("deny = %d %s", rec.Code, rec.Body.String())
	}
	if rec := h.redeem(code, binding); rec.Code != http.StatusUnauthorized {
		t.Fatalf("redeem after deny = %d %s, want 401", rec.Code, rec.Body.String())
	}
	if _, ok := h.rt.codeLogin.lookup(id, h.user.ID, time.Now()); ok {
		t.Fatal("plaintext code still held after deny")
	}
	if !containsAction(h.auditActions(), store.AuditActionLoginCodeDeny) {
		t.Fatalf("audit %v lacks %s", h.auditActions(), store.AuditActionLoginCodeDeny)
	}
	if rec := h.send(http.MethodPost, path, "", "", session); rec.Code != http.StatusNotFound {
		t.Fatalf("second deny = %d, want 404", rec.Code)
	}
}

func TestRevealLoginCode_SaysWhoAsked(t *testing.T) {
	h := newCodeHarness(t, false)
	session := h.userSession()
	id, _, _ := h.pendingCode()
	rec := h.send(http.MethodPost, "/api/v1/auth/sign-in-requests/codes/"+id+"/reveal", "", "", session)
	var out revealLoginCodeResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("reveal = %d %s", rec.Code, rec.Body.String())
	}
	if out.RequesterIP == "" || out.UserAgent == "" || out.CreatedAt.IsZero() {
		t.Fatalf("reveal lacks who asked: %+v", out)
	}
}

func TestCodeLoginDefaultsOff_SavedChoiceKept(t *testing.T) {
	h := newCodeHarness(t, false)
	t.Setenv(envCodeLoginOthers, "")
	ctx := context.Background()
	offered := func() (bool, bool) {
		t.Helper()
		allowed, err := h.rt.codeLoginAllowed(ctx, &h.user)
		if err != nil {
			t.Fatal(err)
		}
		var opts loginOptionsResponse
		rec := h.send(http.MethodGet, "/api/v1/auth/login-options", "", "")
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &opts) != nil {
			t.Fatalf("login options = %d %s", rec.Code, rec.Body.String())
		}
		return allowed, opts.CodeLogin
	}
	if allowed, shown := offered(); allowed || shown {
		t.Fatalf("default: allowed=%t offered=%t, want both false", allowed, shown)
	}
	if err := h.db.SaveCodeLoginSettings(ctx, store.CodeLoginSettings{Others: true, UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if allowed, shown := offered(); !allowed || !shown {
		t.Fatalf("saved on: allowed=%t offered=%t, want both true", allowed, shown)
	}
}
