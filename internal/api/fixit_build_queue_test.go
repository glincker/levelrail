package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/store"
)

func TestBuildQueueFixResumesAHeldQueue(t *testing.T) {
	db := openTestDB(t)
	logger := slog.New(slog.NewTextHandler(discardWriter{}, nil))
	rt := NewRouter(logger, testBrand(), db, WithDeploySafety(db, nil), WithFixit(db))
	cookie := loginTestSession(t, rt, db)
	held := store.BuildQueueState{State: store.BuildQueuePaused, Actor: "dana", Reason: "disk swap", Since: time.Now().Add(-3 * time.Hour)}
	if err := rt.setBuildQueueState(context.Background(), held); err != nil {
		t.Fatal(err)
	}

	for _, step := range []string{"preview", "apply"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/fixes/"+fixit.BuildQueueResumeFixID+"/"+step, ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, body = %s", step, rec.Code, rec.Body.String())
		}
		if step == "preview" && !strings.Contains(rec.Body.String(), "paused by dana: disk swap") {
			t.Fatalf("preview = %s, want who and why", rec.Body.String())
		}
	}
	if st, _ := rt.buildQueueState(context.Background()); st.State != store.BuildQueueRunning {
		t.Fatalf("state = %q, want running", st.State)
	}
}
