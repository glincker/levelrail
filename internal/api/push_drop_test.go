package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type failingPushDelete struct{ PushSubscriptions }

func (failingPushDelete) DeletePushSubscriptionsForUser(context.Context, string) error {
	return errors.New("push store down")
}

func TestDeleteUserRevokesSessionsWhenPushCleanupFails(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.pushSubscriptions = failingPushDelete{rt.pushSubscriptions}
	cookie := loginTestSession(t, rt, db)
	victim := storeUserForTest(t, db, "victim@example.com")
	victimCookie := sessionCookieForTest(t, rt, victim.ID)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/users/"+victim.ID, ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	check := httptest.NewRecorder()
	rt.Handler().ServeHTTP(check, authedRequest(t, victimCookie, http.MethodGet, "/api/v1/apps", ""))
	if check.Code != http.StatusUnauthorized {
		t.Fatalf("session survived: %d", check.Code)
	}
}
