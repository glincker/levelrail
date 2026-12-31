package api

import (
	"net/http"
	"testing"
)

func TestIdempotency_DatabaseCreateReplays(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	path, body := "/api/v1/databases", `{"name":"idemdb","engine":"postgres","version":"16"}`
	first := postWithKey(t, rt, cookie, path, body, "create-1")
	assertReplayed(t, first, postWithKey(t, rt, cookie, path, body, "create-1"), http.StatusCreated)
	if got := postWithKey(t, rt, cookie, path, body, "create-2"); got.Code != http.StatusConflict {
		t.Errorf("new key, same name: status = %d, want 409", got.Code)
	}
}
