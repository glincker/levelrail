package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

const redisWritePath = "/api/v1/databases/main/redis/write"

func TestRedisWrite_CommandsAndOutcomes(t *testing.T) {
	cases := []struct {
		name, body, out, stdin string
		code                   int
	}{
		{"no confirm", `{"action":"delete","key":"k"}`, "", "", http.StatusBadRequest},
		{"unknown action", `{"action":"flushall","key":"k","confirm":"main"}`, "", "", http.StatusBadRequest},
		{"zero ttl", `{"action":"expire","key":"k","confirm":"main"}`, "", "", http.StatusBadRequest},
		{"delete quotes the key", `{"action":"delete","key":"a\"\nFLUSHALL","confirm":"main"}`, "(integer) 1\n", `UNLINK "a\"\x0aFLUSHALL"` + "\n", http.StatusOK},
		{"expire", `{"action":"expire","key":"k","ttl_seconds":60,"confirm":"main"}`, "(integer) 1\n", "EXPIRE \"k\" 60\n", http.StatusOK},
		{"persist without expiry", `{"action":"persist","key":"k","confirm":"main"}`, "(integer) 0\n(integer) 1\n", "PERSIST \"k\"\nEXISTS \"k\"\n", http.StatusOK},
		{"missing key", `{"action":"delete","key":"k","confirm":"main"}`, "(integer) 0\n", "UNLINK \"k\"\n", http.StatusNotFound},
		{"set", `{"action":"set","key":"k","value":"new","expected":"old","confirm":"main"}`, "(integer) 1\n", ` 1 "k" "old" "new"` + "\n", http.StatusOK},
		{"set on a changed value", `{"action":"set","key":"k","value":"new","expected":"old","confirm":"main"}`, "(integer) -1\n", ` 1 "k" "old" "new"` + "\n", http.StatusConflict},
		{"database error", `{"action":"set","key":"k","value":"new","confirm":"main"}`, "(error) WRONGTYPE wrong kind\n", ` 1 "k" "" "new"` + "\n", http.StatusBadRequest},
	}
	rt, db, fake := newViewerTestRouter(t, store.EngineRedis)
	cookie := loginTestSession(t, rt, db)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake.out, fake.stdin, fake.calls = tc.out, "", 0
			rec := viewerDo(t, rt, cookie, http.MethodPost, redisWritePath, tc.body)
			if rec.Code != tc.code || !strings.HasSuffix(fake.stdin, tc.stdin) || (tc.stdin == "" && fake.calls != 0) {
				t.Fatalf("status = %d want %d, calls = %d, stdin = %q, body = %s", rec.Code, tc.code, fake.calls, fake.stdin, rec.Body.String())
			}
		})
	}
	entries, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	audited := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Path, redisWritePath+"#") && e.Ability == AbilityRoot {
			audited++
		}
	}
	if audited == 0 {
		t.Error("a key change left no audit entry")
	}
}

// cancelOnRead cancels the request once the body was read, like a client that disconnects mid-write.
type cancelOnRead struct {
	io.Reader
	cancel context.CancelFunc
}

func (c cancelOnRead) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	c.cancel()
	return n, err
}

func TestDatabaseWrite_DisconnectKeepsAuditRows(t *testing.T) {
	cases := []struct{ name, engine, path, body, out string }{
		{"redis key", store.EngineRedis, redisWritePath, `{"action":"delete","key":"k","confirm":"main"}`, "(integer) 1\n"},
		{"sql", store.EnginePostgres, "/api/v1/databases/main/query/write", `{"sql":"delete from users where id = 1","confirm":"main"}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, fake := newViewerTestRouter(t, tc.engine)
			fake.out = tc.out
			req := authedRequest(t, loginTestSession(t, rt, db), http.MethodPost, tc.path, "")
			ctx, cancel := context.WithCancel(req.Context())
			defer cancel()
			req = req.WithContext(ctx)
			req.Body = io.NopCloser(cancelOnRead{strings.NewReader(tc.body), cancel})
			rt.Handler().ServeHTTP(httptest.NewRecorder(), req)

			entries, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{})
			if err != nil {
				t.Fatal(err)
			}
			route, statement := 0, 0
			for _, e := range entries {
				if e.Path == tc.path {
					route++
				}
				if strings.HasPrefix(e.Path, tc.path+"#") {
					statement++
				}
			}
			if route != 1 || statement != 1 {
				t.Errorf("route rows = %d, statement rows = %d, want 1 and 1", route, statement)
			}
		})
	}
}

func TestRedisWrite_UnknownActionIsNotNoted(t *testing.T) {
	rt, _, fake := newViewerTestRouter(t, store.EngineRedis)
	note := &auditNote{}
	req := httptest.NewRequest(http.MethodPost, redisWritePath, strings.NewReader(`{"action":"flushall","key":"k","confirm":"main"}`))
	req.SetPathValue("name", "main")
	rec := httptest.NewRecorder()
	rt.handleRedisWrite(rec, req.WithContext(context.WithValue(req.Context(), auditNoteKey{}, note)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "action must be") || fake.calls != 0 {
		t.Fatalf("status = %d, calls = %d, body = %s", rec.Code, fake.calls, rec.Body.String())
	}
	if *note != (auditNote{}) {
		t.Errorf("a rejected action reached the audit note: %+v", *note)
	}
}

func TestRedisWrite_ReadTokenForbidden(t *testing.T) {
	rt, db, fake := newViewerTestRouter(t, store.EngineRedis)
	bootstrapTestAdmin(t, db)
	plain := seedMatrixToken(t, db, "redis-reader", []string{AbilityRead, AbilityReadSensitive})
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, redisWritePath, `{"action":"delete","key":"k","confirm":"main"}`, plain))
	if rec.Code != http.StatusForbidden || fake.calls != 0 {
		t.Fatalf("status = %d calls = %d, want 403 and no exec", rec.Code, fake.calls)
	}
}
