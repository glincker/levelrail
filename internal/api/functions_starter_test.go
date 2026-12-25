package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFunctionStarter_StagesAndBuildsWithoutGit(t *testing.T) {
	rt, db, fb, cookie := newUploadRouter(t)
	post := func(name, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/functions/"+name+"/starter", strings.NewReader(body))
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}

	if rec := post("web", `{"starter":"node"}`); rec.Code != http.StatusConflict {
		t.Fatalf("ordinary app: status = %d, want 409, body = %s", rec.Code, rec.Body.String())
	}
	ctx := context.Background()
	if err := db.SetAppSleepIdle(ctx, "web", 10, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppSleepHold(ctx, "web", true, time.Now()); err != nil {
		t.Fatal(err)
	}
	if rec := post("web", `{"starter":"../../etc/passwd"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown starter: status = %d, want 400", rec.Code)
	}
	if rec := post("ghost", `{"starter":"node"}`); rec.Code != http.StatusNotFound {
		t.Errorf("missing app: status = %d, want 404", rec.Code)
	}

	rec := post("web", `{"starter":"webhook"}`)
	var got functionStarterResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("stage = %d %s, %v", rec.Code, rec.Body.String(), err)
	}
	if len(got.RequiredEnv) != 1 || got.RequiredEnv[0] != "WEBHOOK_SECRET" || got.Upload.FileCount == 0 {
		t.Errorf("stage = %+v, want WEBHOOK_SECRET required and files stored", got)
	}
	if again := post("web", `{"starter":"webhook-receiver"}`); again.Code != http.StatusOK || !strings.Contains(again.Body.String(), got.Upload.Hash) {
		t.Errorf("same starter by id = %d %s, want 200 with the same hash", again.Code, again.Body.String())
	}

	fb.release = make(chan struct{})
	postTriggerBuildAccepted(t, rt, cookie, `{"upload_hash":"`+got.Upload.Hash+`","build":{"type":"railpack"}}`)
	if req := fb.awaitCall(t); req.CommitSHA != got.Upload.Hash[:40] {
		t.Errorf("CommitSHA = %q, want the starter upload hash prefix", req.CommitSHA)
	}
	close(fb.release)
}
