package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPasswordProblem_CommonAndOwnName(t *testing.T) {
	rt, _ := newTestRouter(t)
	cases := []struct {
		pw      string
		names   []string
		refused bool
	}{
		{"password123456", nil, true},
		{"PassWord123!", nil, true},
		{"abcdefgh", nil, true},
		{"qwertyuiop", nil, true},
		{"xx-samantha-9", []string{"samantha@example.com"}, true},
		{"the Lovelace key", []string{"a@example.com", "Ada Lovelace"}, true},
		{"correct-horse-battery-staple", []string{"ada@example.com", "Al"}, false},
		{"password-123", []string{"c@example.com"}, false},
	}
	for _, c := range cases {
		if got := rt.passwordProblem(context.Background(), "password", c.pw, c.names...); (got != "") != c.refused {
			t.Errorf("%q: message %q, refused want %v", c.pw, got, c.refused)
		}
	}
}

func TestChangePassword_RefusesCommonPassword(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rec := httptest.NewRecorder()
	body := `{"current_password":"` + testAdminPassword + `","new_password":"password123456"}`
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/auth/password", body))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "commonly used") {
		t.Fatalf("status = %d %s, want 400 for a well known password", rec.Code, rec.Body.String())
	}
}
