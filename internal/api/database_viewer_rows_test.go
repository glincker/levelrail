package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/dbaudit"
	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const (
	rowEditPath   = "/api/v1/databases/main/tables/public/users/rows/edit"
	rowEditChange = `"changes":[{"op":"update","original":{"id":"1","name":"old-private"},"values":{"name":"new-private"}}]`
	rowEditMeta   = "attname,pk,generated,identity,kind,refs\nid,t,,,r,\nname,f,,,r,\n"
)

func TestEditDatabaseRows_ReviewApplyAndConflict(t *testing.T) {
	rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
	var logs bytes.Buffer
	rt.logger = slog.New(slog.NewTextHandler(&logs, nil))
	cookie := loginTestSession(t, rt, db)

	rec := viewerDo(t, rt, cookie, http.MethodPost, rowEditPath, `{`+rowEditChange+`}`)
	if rec.Code != http.StatusBadRequest || fake.calls != 0 {
		t.Fatalf("without confirm: status = %d, calls = %d", rec.Code, fake.calls)
	}

	fake.out = rowEditMeta
	rec = viewerDo(t, rt, cookie, http.MethodPost, rowEditPath, `{"dry_run":true,`+rowEditChange+`}`)
	var got databaseRowEditResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("review: status = %d, body = %s, err = %v", rec.Code, rec.Body.String(), err)
	}
	if got.Applied || got.Updated != 1 || len(got.Statements) != 1 || strings.Contains(fake.stdin, "UPDATE") {
		t.Errorf("review = %+v, stdin = %s", got, fake.stdin)
	}

	// The canned table description is no row result, so the edit applies without a way back.
	rec = viewerDo(t, rt, cookie, http.MethodPost, rowEditPath, `{"confirm":"main",`+rowEditChange+`}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"applied":true`) || !strings.Contains(fake.stdin, got.Statements[0]) {
		t.Fatalf("apply: status = %d, body = %s, stdin = %s", rec.Code, rec.Body.String(), fake.stdin)
	}
	if !strings.Contains(strings.Join(fake.cmd, " "), "default_transaction_read_only=off") {
		t.Errorf("cmd = %v", fake.cmd)
	}

	entries, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	trail, _ := json.Marshal(entries)
	if strings.Count(string(trail), rowEditPath+"#") != 1 {
		t.Errorf("want one statement audit row, trail = %s", trail)
	}
	if strings.Contains(string(trail)+logs.String(), "-private") {
		t.Error("a row value reached the audit trail or the log")
	}
}

func TestEditDatabaseRows_ReadTokenForbidden(t *testing.T) {
	rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
	bootstrapTestAdmin(t, db)
	plain := seedMatrixToken(t, db, "row-reader", []string{AbilityRead, AbilityReadSensitive, AbilityWrite})
	for _, body := range []string{`{"dry_run":true,` + rowEditChange + `}`, `{"confirm":"main",` + rowEditChange + `}`} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, rowEditPath, body, plain))
		if rec.Code != http.StatusForbidden || fake.calls != 0 {
			t.Fatalf("status = %d calls = %d, want 403 and no exec", rec.Code, fake.calls)
		}
	}
}

func TestEditDatabaseRows_DatabaseErrorIsNotApplied(t *testing.T) {
	rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
	cookie := loginTestSession(t, rt, db)
	fake.fail = &docker.ExecExitError{ExitCode: 3, Stderr: "ERROR:  permission denied\n"}
	rec := viewerDo(t, rt, cookie, http.MethodPost, rowEditPath, `{"confirm":"main",`+rowEditChange+`}`)
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "applied") {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

// editFailRuntime answers the plan's catalog read and fails the edit itself.
type editFailRuntime struct {
	*fakeViewerRuntime
	err error
}

func (f *editFailRuntime) ExecWithInput(ctx context.Context, id string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	rc, err := f.fakeViewerRuntime.ExecWithInput(ctx, id, cmd, stdin)
	if err == nil && f.err != nil && strings.Contains(f.stdin, "COMMIT;") {
		return nil, f.err
	}
	return rc, err
}

func TestEditDatabaseRows_AuditCountsOnlyAppliedRows(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		status  int
		code    string
		rows    int64
		outcome string
	}{
		{"applied", nil, http.StatusOK, "", 1, dbaudit.OutcomeOK},
		{"refused", &docker.ExecExitError{ExitCode: 3, Stderr: "ERROR:  permission denied\n"}, http.StatusBadRequest, "", 0, dbaudit.OutcomeRejected},
		{"timeout", dbviewer.ErrTimeout, http.StatusGatewayTimeout, "outcome_unknown", 0, dbaudit.OutcomeTimeout},
		{"lost", io.ErrUnexpectedEOF, http.StatusBadGateway, "outcome_unknown", 0, dbaudit.OutcomeError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, fake, w := auditedRouter(t, false)
			fake.out = rowEditMeta
			rt.execRuntime = func(string) (docker.Runtime, error) { return &editFailRuntime{fake, tc.err}, nil }
			rec := viewerDo(t, rt, loginTestSession(t, rt, db), http.MethodPost, rowEditPath, `{"confirm":"main",`+rowEditChange+`}`)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.code) {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			w.Flush(context.Background())
			rows, _, err := db.ListDatabaseStatementAudits(context.Background(), store.DatabaseStatementAuditFilter{DatabaseName: "main"})
			if err != nil || len(rows) != 1 {
				t.Fatalf("audit rows = %+v, err = %v", rows, err)
			}
			if rows[0].OpKind != "rows_edit" || rows[0].RowsReturned != tc.rows || rows[0].Outcome != tc.outcome {
				t.Errorf("audit = %s, %d rows, %s", rows[0].OpKind, rows[0].RowsReturned, rows[0].Outcome)
			}
		})
	}
}

func TestDatabaseQueryWrite_OutcomeUnknown(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		status int
	}{
		"timeout": {dbviewer.ErrTimeout, http.StatusGatewayTimeout},
		"killed":  {&docker.ExecExitError{ExitCode: 137}, http.StatusBadGateway},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
			rt.execRuntime = func(string) (docker.Runtime, error) { return &editFailRuntime{fake, tc.err}, nil }
			cookie := loginTestSession(t, rt, db)
			rec := viewerDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/main/query/write", `{"sql":"delete from t where id = 1","confirm":"main"}`)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), "outcome_unknown") {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			hist := viewerDo(t, rt, cookie, http.MethodGet, "/api/v1/databases/main/query-history", "")
			if !strings.Contains(hist.Body.String(), "may or may not be applied") {
				t.Errorf("history = %s", hist.Body.String())
			}
		})
	}
}
