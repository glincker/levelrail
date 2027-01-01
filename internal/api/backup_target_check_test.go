package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

type fakeDraftTester struct {
	fakeBackupTargetTester
	report backup.CheckReport
	seen   []backup.Destination
}

func (f *fakeDraftTester) CheckDraft(_ context.Context, dest backup.Destination, _ bool) backup.CheckReport {
	f.seen = append(f.seen, dest)
	return f.report
}

const (
	checkTargetPath = "/api/v1/backup-targets/check"
	checkTargetBody = `{"provider":"custom","endpoint":"https://s3.example.com","region":"eu","bucket":"b","access_key_id":"AKID","secret_access_key":"topsecret"}`
)

func TestCheckBackupTargetStoresNothing(t *testing.T) {
	t.Parallel()
	setter := &fakeBackupSecretsSetter{}
	tester := &fakeDraftTester{report: backup.CheckReport{Message: "the secret key is wrong", Fields: map[string]string{"secret_access_key": "the secret key is wrong"}}}
	rt, db := newTestRouterWithBackupTargetTest(t, setter, tester)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, checkTargetPath, checkTargetBody))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got backup.CheckReport
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.OK || got.Fields["secret_access_key"] == "" {
		t.Fatalf("report = %+v", got)
	}
	if len(tester.seen) != 1 || tester.seen[0].SecretAccessKey != "topsecret" || tester.seen[0].Bucket != "b" {
		t.Fatalf("destinations = %+v", tester.seen)
	}
	targets, err := db.ListBackupTargets(context.Background())
	if err != nil || len(targets) != 0 || len(setter.calls) != 0 {
		t.Fatalf("stored targets = %d, secrets = %d, err = %v", len(targets), len(setter.calls), err)
	}
	entries, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	audit, _ := json.Marshal(entries)
	if !strings.Contains(string(audit), "s3.example.com") || strings.Contains(string(audit), "topsecret") {
		t.Fatalf("audit = %s", audit)
	}
}

func TestCheckBackupTargetRefusals(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, ability, body string
		want                int
		tester              BackupTargetTester
	}{
		{"read only token", AbilityRead, checkTargetBody, http.StatusForbidden, &fakeDraftTester{}},
		{"missing bucket", AbilityWriteSensitive, strings.Replace(checkTargetBody, `"bucket":"b",`, "", 1), http.StatusBadRequest, &fakeDraftTester{}},
		{"unknown connection", AbilityWriteSensitive, `{"provider":"aws","bucket":"b","use_connection":"backup:nope"}`, 0, &fakeDraftTester{}},
		{"tester cannot check drafts", AbilityWriteSensitive, checkTargetBody, http.StatusNotImplemented, &fakeBackupTargetTester{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouterWithBackupTargetTest(t, &fakeBackupSecretsSetter{}, tc.tester)
			rec := tokenDo(rt, saveCancelToken(t, db, tc.ability), tc.body, checkTargetPath)
			if tc.want != 0 && rec.Code != tc.want || rec.Code < 400 {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tc.want, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "topsecret") {
				t.Fatalf("response echoes the secret: %s", rec.Body.String())
			}
			if d, ok := tc.tester.(*fakeDraftTester); ok && len(d.seen) != 0 {
				t.Fatalf("connected anyway: %+v", d.seen)
			}
		})
	}
}

func TestCheckBackupTargetHidesInternalAddresses(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouterWithBackupTargetTest(t, &fakeBackupSecretsSetter{}, &fakeDraftTester{})
	body := `{"provider":"sftp","endpoint":"127.0.0.1:22","bucket":"d","access_key_id":"u","secret_access_key":"p","host_key":"x"}`
	rec := tokenDo(rt, saveCancelToken(t, db, AbilityWriteSensitive), body, checkTargetPath)
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "127.0.0.1") {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestCheckBackupTargetRateLimited(t *testing.T) {
	t.Parallel()
	tester := &fakeDraftTester{}
	rt, db := newTestRouterWithBackupTargetTest(t, &fakeBackupSecretsSetter{}, tester)
	token := saveCancelToken(t, db, AbilityWriteSensitive)
	last := 0
	for range 11 {
		last = tokenDo(rt, token, checkTargetBody, checkTargetPath).Code
	}
	if last != http.StatusTooManyRequests || len(tester.seen) != 10 {
		t.Fatalf("status = %d, connections = %d", last, len(tester.seen))
	}
}
