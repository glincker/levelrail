package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestAccountChangeMail_PasswordChange(t *testing.T) {
	h := newCodeHarness(t, false)
	mail := &addressedMail{}
	h.rt.emailSender = mail
	own := h.userSession()

	bad := `{"current_password":"wrong-password-here","new_password":"a-new-strong-password"}`
	if rec := h.send(http.MethodPut, "/api/v1/auth/password", bad, "", own); rec.Code == http.StatusNoContent {
		t.Fatal("wrong current password was accepted")
	}
	if mail.count(codeTestEmail) != 0 {
		t.Fatal("a refused change must not send mail")
	}
	good := `{"current_password":"` + codeTestPassword + `","new_password":"a-new-strong-password"}`
	if rec := h.send(http.MethodPut, "/api/v1/auth/password", good, "", own); rec.Code != http.StatusNoContent {
		t.Fatalf("change status = %d: %s", rec.Code, rec.Body.String())
	}
	waitForAddressedMail(t, mail, codeTestEmail)
	body := mail.last(codeTestEmail)
	for _, want := range []string{"Your password was changed", "Time: ", "Browser: ", "Address: "} {
		if !strings.Contains(body, want) {
			t.Errorf("mail lacks %q: %q", want, body)
		}
	}
	if strings.Contains(body, "a-new-strong-password") || strings.Contains(body, codeTestPassword) {
		t.Error("mail carries a password")
	}
}
