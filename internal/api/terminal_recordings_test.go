package api

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/termrec"
)

type recordingKeys struct{}

func (recordingKeys) NewDataKey(save func([]byte) error) ([]byte, error) {
	return bytes.Repeat([]byte{7}, 32), save([]byte("wrapped"))
}

func (recordingKeys) OpenDataKey([]byte) ([]byte, error) { return bytes.Repeat([]byte{7}, 32), nil }

type recordingOn struct{}

func (recordingOn) Limits(context.Context) termrec.Limits {
	return termrec.Limits{Enabled: true, MaxSessionBytes: 1 << 20, QueueChunks: 16}
}

func TestTerminalRecordingAccess(t *testing.T) {
	fake := newFakeTTYAppRuntime()
	rt, cookie := newTerminalTestRouter(t, fake)
	db, ok := rt.apps.(*store.DB)
	if !ok {
		t.Fatal("test router is not backed by *store.DB")
	}
	rt.WithTerminalRecording(termrec.New(db, recordingKeys{}, recordingOn{}, secretmask.New(), discardLogger()))
	ctx := context.Background()
	web := store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000}
	other := store.DesiredService{Name: "other", Image: "levelrail/web:1", Port: 3001}
	if err := db.SaveDesiredService(ctx, other); err != nil {
		t.Fatal(err)
	}
	for id, abilities := range map[string][]string{"admin": {AbilityRoot}, "dev": {AbilityRead, AbilityDeploy}} {
		if err := db.SaveAPIToken(ctx, store.APIToken{ID: id, Name: id, TokenHash: hashToken("tok-" + id), Abilities: abilities}); err != nil {
			t.Fatal(err)
		}
	}

	dialTestTerminal(t, rt, cookie, "?command=cat&command=%2Fetc%2Fhosts")
	select {
	case <-fake.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the terminal session was never opened")
	}
	fake.sess.out <- []byte("hello from web\r\n")
	close(fake.sess.out)
	var id string
	waitForCondition(t, func() bool {
		rows, err := db.ListTerminalRecordings(ctx, 10, 0)
		if err != nil || len(rows) != 1 || rows[0].State != store.TerminalRecordingComplete {
			return false
		}
		id = rows[0].ID
		return true
	}, "the recording to finish")

	call := func(method, path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer tok-"+token)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	replay := "/api/v1/apps/web/terminal-recordings/" + id
	remove := "/api/v1/terminal-recordings/" + id

	for _, tc := range []struct {
		method, path, token string
		want                int
	}{
		{http.MethodGet, replay, "", http.StatusUnauthorized},
		{http.MethodGet, replay, "dev", http.StatusForbidden},
		{http.MethodDelete, remove, "dev", http.StatusForbidden},
		{http.MethodGet, "/api/v1/apps/other/terminal-recordings/" + id, "admin", http.StatusNotFound},
		{http.MethodGet, replay, "admin", http.StatusOK},
	} {
		if got := call(tc.method, tc.path, tc.token); got.Code != tc.want {
			t.Errorf("%s %s as %q = %d, want %d: %s", tc.method, tc.path, tc.token, got.Code, tc.want, got.Body.String())
		}
	}
	if body := call(http.MethodGet, replay, "admin").Body.String(); !strings.Contains(body, "hello from web") || !strings.Contains(body, `"command":"cat /etc/hosts"`) {
		t.Errorf("replay body = %s", body)
	}

	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, web); err != nil {
		t.Fatal(err)
	}
	if got := call(http.MethodGet, replay, "admin"); got.Code != http.StatusNotFound {
		t.Errorf("recreated app reads old recording: %d", got.Code)
	}
	// The old app is gone, so a caller with a deny policy gets none of its recording.
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_deny", Name: "deny-other", Document: `{"Statement":[{"Effect":"Deny","Action":["*"],"Resource":["app:other"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_deny", "pol_deny", store.PrincipalTypeToken, "admin"); err != nil {
		t.Fatal(err)
	}
	if got := call(http.MethodGet, "/api/v1/terminal-recordings", "admin"); got.Code != http.StatusOK || strings.Contains(got.Body.String(), id) {
		t.Errorf("restricted list = %d: %s", got.Code, got.Body.String())
	}
	if got := call(http.MethodDelete, remove, "admin"); got.Code != http.StatusNotFound {
		t.Errorf("restricted delete = %d, want 404", got.Code)
	}
	if err := db.DeletePolicy(ctx, "pol_deny"); err != nil {
		t.Fatal(err)
	}
	if got := call(http.MethodDelete, remove, "admin"); got.Code != http.StatusNoContent {
		t.Errorf("delete = %d: %s", got.Code, got.Body.String())
	}
}

func TestTerminalRecordingServerRoutesHonourAppDeny(t *testing.T) {
	t.Parallel()
	rt, _ := newTerminalTestRouter(t, newFakeTTYAppRuntime())
	db, ok := rt.apps.(*store.DB)
	if !ok {
		t.Fatal("test router is not backed by *store.DB")
	}
	rt.WithTerminalRecording(termrec.New(db, recordingKeys{}, recordingOn{}, secretmask.New(), discardLogger()))
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "live", Image: "levelrail/web:1", Port: 3001}); err != nil {
		t.Fatal(err)
	}
	live, err := db.GetDesiredService(ctx, "live")
	if err != nil {
		t.Fatal(err)
	}
	// "gone" and "gone-denied" have no app row, like recordings of a deleted app.
	incarnations := map[string]string{"live": live.Incarnation}
	for _, app := range []string{"web", "live", "gone", "gone-denied"} {
		if err := db.CreateTerminalRecording(ctx, store.TerminalRecording{ID: "rec-" + app, AppName: app, Incarnation: incarnations[app], WrappedKey: []byte("wrapped"), StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"admin", "limited"} {
		if err := db.SaveAPIToken(ctx, store.APIToken{ID: id, Name: id, TokenHash: hashToken("tok-" + id), Abilities: []string{AbilityRoot}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_deny", Name: "deny", Document: `{"Statement":[{"Effect":"Deny","Action":["root"],"Resource":["app:web","app:gone-denied"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_deny", "pol_deny", store.PrincipalTypeToken, "limited"); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer tok-"+token)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	list := func(token string) string {
		t.Helper()
		rec := call(http.MethodGet, "/api/v1/terminal-recordings", token)
		if rec.Code != http.StatusOK {
			t.Fatalf("list as %s = %d: %s", token, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}

	if body := list("limited"); strings.Contains(body, `"rec-web"`) || strings.Contains(body, `"rec-gone-denied"`) || strings.Contains(body, `"rec-gone"`) || !strings.Contains(body, `"rec-live"`) {
		t.Errorf("list for the denied caller = %s", body)
	}
	// The request id differs on every call, so it is left out of the comparison.
	answer := func(rec *httptest.ResponseRecorder) string {
		body, _, _ := strings.Cut(rec.Body.String(), `"request_id"`)
		return body
	}
	missing := answer(call(http.MethodDelete, "/api/v1/terminal-recordings/nope", "limited"))
	for _, id := range []string{"rec-web", "rec-gone", "rec-gone-denied"} {
		got := call(http.MethodDelete, "/api/v1/terminal-recordings/"+id, "limited")
		if got.Code != http.StatusNotFound || answer(got) != missing {
			t.Errorf("denied delete of %s = %d %s, want the unknown id answer %s", id, got.Code, got.Body.String(), missing)
		}
	}
	if got := call(http.MethodDelete, "/api/v1/terminal-recordings/rec-live", "limited"); got.Code != http.StatusNoContent {
		t.Errorf("allowed delete = %d: %s", got.Code, got.Body.String())
	}
	if body := list("admin"); !strings.Contains(body, `"rec-web"`) || !strings.Contains(body, `"rec-gone-denied"`) || !strings.Contains(body, `"rec-gone"`) || strings.Contains(body, `"rec-live"`) {
		t.Errorf("list for the undenied caller = %s", body)
	}
	if got := call(http.MethodDelete, "/api/v1/terminal-recordings/rec-gone", "admin"); got.Code != http.StatusNoContent {
		t.Errorf("undenied delete of a deleted app recording = %d: %s", got.Code, got.Body.String())
	}

	// Newer recordings the caller cannot see must not push the visible one past the limit.
	if err := db.CreateTerminalRecording(ctx, store.TerminalRecording{ID: "rec-live", AppName: "live", Incarnation: live.Incarnation, WrappedKey: []byte("wrapped"), StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for i := range terminalRecordingListLimit {
		if err := db.CreateTerminalRecording(ctx, store.TerminalRecording{ID: fmt.Sprintf("rec-web-%d", i), AppName: "web", WrappedKey: []byte("wrapped"), StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if body := list("limited"); strings.Contains(body, `"rec-web`) || !strings.Contains(body, `"rec-live"`) {
		t.Errorf("list for the denied caller past the limit = %s", body)
	}
}

func TestTerminalRecordingListFiltersBeforeTheLimit(t *testing.T) {
	t.Parallel()
	rt, _ := newTerminalTestRouter(t, newFakeTTYAppRuntime())
	db, ok := rt.apps.(*store.DB)
	if !ok {
		t.Fatal("test router is not backed by *store.DB")
	}
	rt.WithTerminalRecording(termrec.New(db, recordingKeys{}, recordingOn{}, secretmask.New(), discardLogger()))
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "other", Image: "levelrail/web:1", Port: 3001}); err != nil {
		t.Fatal(err)
	}
	add := func(id, app string, at time.Time) {
		svc, err := db.GetDesiredService(ctx, app)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.CreateTerminalRecording(ctx, store.TerminalRecording{ID: id, AppName: app, Incarnation: svc.Incarnation,
			WrappedKey: []byte("wrapped"), StartedAt: at, State: store.TerminalRecordingComplete}); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now().Add(-time.Hour)
	add("rec_mine", "web", start)
	for i := range terminalRecordingListLimit {
		add(fmt.Sprintf("rec_other_%d", i), "other", start.Add(time.Duration(i+1)*time.Second))
	}
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "admin", Name: "admin", TokenHash: hashToken("tok-admin"), Abilities: []string{AbilityRoot}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_deny", Name: "deny-other", Document: `{"Statement":[{"Effect":"Deny","Action":["*"],"Resource":["app:other"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_deny", "pol_deny", store.PrincipalTypeToken, "admin"); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/terminal-recordings", nil)
	req.Header.Set("Authorization", "Bearer tok-admin")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if body := rec.Body.String(); rec.Code != http.StatusOK || !strings.Contains(body, "rec_mine") || strings.Contains(body, "rec_other_") {
		t.Fatalf("restricted list = %d: %.300s", rec.Code, body)
	}
}
