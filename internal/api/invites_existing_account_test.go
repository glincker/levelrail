package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandleCreateInvite_ExistingAccountRefused(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	storeUserForTest(t, db, "colleague@example.com")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/invites", createInviteBody("Colleague@Example.com", RoleOperator)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
	pending, err := db.ListPendingInvites(context.Background())
	if err != nil {
		t.Fatalf("ListPendingInvites() error = %v", err)
	}
	if len(pending) != 0 {
		t.Errorf("pending invites = %d, want 0", len(pending))
	}
}

func TestHandleAcceptInvite_ExistingAccountKeepsInvite(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	createRec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(createRec, authedRequest(t, cookie, http.MethodPost, "/api/v1/invites", createInviteBody("late@example.com", RoleOperator)))
	var created createInviteResponse
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	// The account appears after the invite was sent (sign up or SSO).
	storeUserForTest(t, db, "late@example.com")

	body := acceptInviteBody(tokenFromResetEmail(t, created.Link), "a-new-strong-password")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/invites/accept", strings.NewReader(body)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
	inv, err := db.GetInviteByID(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("GetInviteByID() error = %v", err)
	}
	if inv.AcceptedAt != nil {
		t.Error("invite was spent by a refused accept")
	}
}
