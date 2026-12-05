package api

import (
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/backup"
)

func TestDatabaseStopStart_RefusedWhileCloneFills(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	release, ok := backup.ClaimCloneFill("filling-copy")
	if !ok {
		t.Fatal("claim failed")
	}
	defer release()
	for _, action := range []string{"start", "stop"} {
		code, body := teamDo(t, rt, http.MethodPost, "/api/v1/databases/filling-copy/"+action, "", withCookie(cookie))
		if code != http.StatusConflict {
			t.Errorf("%s = %d %s", action, code, body)
		}
	}
}
