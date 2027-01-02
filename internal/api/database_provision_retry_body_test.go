package api

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/dbprovision"
)

func TestRetryDatabaseProvisionBody(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db)
	cookie := loginTestSession(t, rt, db)
	mustCreateDatabase(t, rt, cookie, `{"name":"main","engine":"redis","version":"7"}`)
	dbprovision.NewRecorder(db).Open(context.Background(), "main").Fail(dbprovision.StepCreateVolume, errors.New("pull failed"))
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"fix":`, http.StatusBadRequest},
		{`{"fix":1}`, http.StatusBadRequest},
		{"", http.StatusAccepted},
	} {
		if rec := doDB(t, rt, cookie, http.MethodPost, "/api/v1/databases/main/provision/retry", tc.body); rec.Code != tc.want {
			t.Fatalf("body %q: status %d, want %d: %s", tc.body, rec.Code, tc.want, rec.Body.String())
		}
	}
}
