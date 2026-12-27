package api

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func listAuditLog(t *testing.T, rt *Router, cookie *http.Cookie) []auditLogEntryResource {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/audit-log", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /audit-log status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var got []auditLogEntryResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode audit log: %v", err)
	}
	return got
}

// TestAudit_WriteRequestRecorded covers (a) from the task spec: a real
// AbilityWrite request (app creation) must produce a matching audit
// entry with the right actor and status.
func TestAudit_WriteRequestRecorded(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps", `{"name":"web","image":"levelrail/web:1","port":3000}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create app status = %d, want %d, body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	entries := listAuditLog(t, rt, cookie)
	var found *auditLogEntryResource
	for i := range entries {
		if entries[i].Method == http.MethodPost && entries[i].Path == "/api/v1/apps" {
			found = &entries[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("no audit entry recorded for POST /api/v1/apps, got %+v", entries)
	}
	if found.StatusCode != http.StatusCreated {
		t.Errorf("StatusCode = %d, want %d", found.StatusCode, http.StatusCreated)
	}
	if found.ActorType != "session" {
		t.Errorf("ActorType = %q, want %q", found.ActorType, "session")
	}
	if found.ActorName != testAdminUsername {
		t.Errorf("ActorName = %q, want %q", found.ActorName, testAdminUsername)
	}
	if found.Ability != AbilityWrite {
		t.Errorf("Ability = %q, want %q", found.Ability, AbilityWrite)
	}
}

// TestAudit_ReadRequestNotRecorded covers (b) from the task spec: an
// AbilityRead request must never produce an audit entry.
func TestAudit_ReadRequestNotRecorded(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("list apps status = %d, want %d", rec.Code, http.StatusOK)
	}

	entries := listAuditLog(t, rt, cookie)
	for _, e := range entries {
		if e.Method == http.MethodGet && e.Path == "/api/v1/apps" {
			t.Fatalf("GET /api/v1/apps (AbilityRead) must not be audited, found %+v", e)
		}
	}
}

// TestAudit_FailedRequestRecorded proves the audit log isn't just a
// success log: a real non-2xx response from a real handler (malformed
// create-app body) still gets recorded with its real status code.
func TestAudit_FailedRequestRecorded(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps", `{not json`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed create app status = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	entries := listAuditLog(t, rt, cookie)
	var found *auditLogEntryResource
	for i := range entries {
		if entries[i].Method == http.MethodPost && entries[i].Path == "/api/v1/apps" {
			found = &entries[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("no audit entry recorded for the failed POST /api/v1/apps, got %+v", entries)
	}
	if found.StatusCode != http.StatusBadRequest {
		t.Errorf("StatusCode = %d, want %d (a failed request must still be audited with its real status)", found.StatusCode, http.StatusBadRequest)
	}
}

// TestAudit_TokenActorRecorded covers a bearer-token caller: ActorType
// must be "token" and ActorName must be the token's own stored Name,
// not a placeholder.
func TestAudit_TokenActorRecorded(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	const plaintext = "write-scoped-token" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(ctx, store.APIToken{
		ID: "tok_write", Name: "ci deploy bot", TokenHash: hashToken(plaintext), Abilities: []string{AbilityWrite}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed token: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps", strings.NewReader(`{"name":"worker","image":"levelrail/worker:1","port":4000}`))
	req.Header.Set("Authorization", "Bearer "+plaintext)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create app status = %d, want %d, body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	entries := listAuditLog(t, rt, cookie)
	var found *auditLogEntryResource
	for i := range entries {
		if entries[i].ActorType == "token" {
			found = &entries[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("no token-actor audit entry recorded, got %+v", entries)
	}
	if found.ActorID != "tok_write" {
		t.Errorf("ActorID = %q, want %q", found.ActorID, "tok_write")
	}
	if found.ActorName != "ci deploy bot" {
		t.Errorf("ActorName = %q, want the token's own stored Name, got %q", found.ActorName, found.ActorName)
	}
}

// TestAuditLogRoute_RequiresRoot proves GET /api/v1/audit-log is gated
// at AbilityRoot, not merely AbilityRead: a token scoped to read (or any
// non-root ability) must be forbidden.
func TestAuditLogRoute_RequiresRoot(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()

	const plaintext = "read-only-token" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(ctx, store.APIToken{
		ID: "tok_ro", Name: "read only", TokenHash: hashToken(plaintext), Abilities: []string{AbilityRead}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed token: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/audit-log", nil)
	req.Header.Set("Authorization", "Bearer "+plaintext)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d: a read-scoped token must not reach the audit log", rec.Code, http.StatusForbidden)
	}
}

// TestAuditLogRoute_Pagination exercises ?limit and ?before against a
// real store, through the real handler.
func TestAuditLogRoute_Pagination(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	// Seed three write-ability requests worth of audit history directly,
	// so pagination has deterministic, well-separated timestamps to work
	// with rather than depending on real wall-clock request timing.
	// Later than the sign-in row loginTestSession records, so it stays the newest.
	base := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Hour)
	for i, id := range []string{"aud_seed_1", "aud_seed_2", "aud_seed_3"} {
		e := store.AuditEntry{
			ID:         id,
			ActorType:  "session",
			ActorID:    "user_seed",
			ActorName:  "seed",
			Ability:    AbilityWrite,
			Method:     http.MethodPost,
			Path:       "/api/v1/apps",
			StatusCode: http.StatusCreated,
			RemoteAddr: "127.0.0.1",
			CreatedAt:  store.FormatAuditTime(base.Add(time.Duration(i) * time.Hour)),
		}
		if err := db.SaveAuditEntry(ctx, e); err != nil {
			t.Fatalf("seed audit entry %s: %v", id, err)
		}
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/audit-log?limit=2", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var page1 []auditLogEntryResource
	if err := json.Unmarshal(rec.Body.Bytes(), &page1); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(page1) != 2 {
		t.Fatalf("len(page1) = %d, want 2", len(page1))
	}
	if page1[0].ID != "aud_seed_3" || page1[1].ID != "aud_seed_2" {
		t.Fatalf("page1 order = [%s %s], want [aud_seed_3 aud_seed_2]", page1[0].ID, page1[1].ID)
	}

	before := page1[len(page1)-1].CreatedAt
	rec2 := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec2, authedRequest(t, cookie, http.MethodGet, "/api/v1/audit-log?before="+url.QueryEscape(before), ""))
	if rec2.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec2.Code, http.StatusOK, rec2.Body.String())
	}
	var page2 []auditLogEntryResource
	if err := json.Unmarshal(rec2.Body.Bytes(), &page2); err != nil {
		t.Fatalf("decode: %v", err)
	}
	found := false
	for _, e := range page2 {
		if e.ID == "aud_seed_1" {
			found = true
		}
		if e.ID == "aud_seed_3" || e.ID == "aud_seed_2" {
			t.Errorf("page2 must not repeat entries already seen in page1, got %s", e.ID)
		}
	}
	if !found {
		t.Errorf("page2 missing aud_seed_1, got %+v", page2)
	}
}

// TestAuditLogRoute_FilterByPathAndMethod proves ?path and ?method scope
// the result to one resource's own config-change trail (the shape
// EnvEditor's recent-activity panel relies on): a PUT to one app's own
// path, filtered by that exact path and method, must exclude a POST to
// the collection endpoint and a PUT to a different app's path.
func TestAuditLogRoute_FilterByPathAndMethod(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	createRec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(createRec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps", `{"name":"web","image":"levelrail/web:1","port":3000}`))
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create app status = %d, want %d, body = %s", createRec.Code, http.StatusCreated, createRec.Body.String())
	}

	otherCreateRec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(otherCreateRec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps", `{"name":"worker","image":"levelrail/worker:1","port":4000}`))
	if otherCreateRec.Code != http.StatusCreated {
		t.Fatalf("create other app status = %d, want %d, body = %s", otherCreateRec.Code, http.StatusCreated, otherCreateRec.Body.String())
	}

	updateRec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(updateRec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web", `{"name":"web","image":"levelrail/web:2","port":3000,"env":{"FOO":"bar"}}`))
	if updateRec.Code != http.StatusOK {
		t.Fatalf("update app status = %d, want %d, body = %s", updateRec.Code, http.StatusOK, updateRec.Body.String())
	}

	otherUpdateRec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(otherUpdateRec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/worker", `{"name":"worker","image":"levelrail/worker:2","port":4000}`))
	if otherUpdateRec.Code != http.StatusOK {
		t.Fatalf("update other app status = %d, want %d, body = %s", otherUpdateRec.Code, http.StatusOK, otherUpdateRec.Body.String())
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/audit-log?path="+url.QueryEscape("/api/v1/apps/web")+"&method=PUT", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var got []auditLogEntryResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len(got) = %d, want 1, got %+v", len(got), got)
	}
	if got[0].Path != "/api/v1/apps/web" || got[0].Method != http.MethodPut {
		t.Errorf("got[0] = %+v, want path=/api/v1/apps/web method=PUT", got[0])
	}
}

// TestAuditLogRoute_CSVExport proves ?format=csv returns the same rows
// as the JSON view, as a CSV attachment, respecting the same ?path/
// ?method filters.
func TestAuditLogRoute_CSVExport(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps", `{"name":"web","image":"levelrail/web:1","port":3000}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create app status = %d, want %d, body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	csvRec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(csvRec, authedRequest(t, cookie, http.MethodGet, "/api/v1/audit-log?format=csv&path="+url.QueryEscape("/api/v1/apps")+"&method=POST", ""))
	if csvRec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", csvRec.Code, http.StatusOK, csvRec.Body.String())
	}
	if ct := csvRec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Errorf("Content-Type = %q, want text/csv prefix", ct)
	}
	if cd := csvRec.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") {
		t.Errorf("Content-Disposition = %q, want an attachment", cd)
	}

	reader := csv.NewReader(strings.NewReader(csvRec.Body.String()))
	rows, err := reader.ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("len(rows) = %d, want 2 (header + one entry), got %v", len(rows), rows)
	}
	wantHeader := []string{"id", "actor_type", "actor_id", "actor_name", "ability", "method", "path", "status_code", "remote_addr", "created_at", "client_kind", "agent_name", "agent_client", "on_behalf_of", "action"}
	if !reflect.DeepEqual(rows[0], wantHeader) {
		t.Errorf("header row = %v, want %v", rows[0], wantHeader)
	}
	if rows[1][5] != http.MethodPost || rows[1][6] != "/api/v1/apps" {
		t.Errorf("row = %v, want method=POST path=/api/v1/apps", rows[1])
	}
	if rows[1][7] != strconv.Itoa(http.StatusCreated) {
		t.Errorf("status_code column = %q, want %d", rows[1][7], http.StatusCreated)
	}
}

// TestAudit_ClientKind_CLI proves a request carrying the CLI's own
// User-Agent (cmd/levelrail-cli/client.go's apiclient.WithUserAgent) is
// recorded with client_kind "cli".
func TestAudit_ClientKind_CLI(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	const plaintext = "cli-actor-token" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(ctx, store.APIToken{
		ID: "tok_cli", Name: "cli token", TokenHash: hashToken(plaintext), Abilities: []string{AbilityWrite}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed token: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps", strings.NewReader(`{"name":"cliapp","image":"levelrail/cliapp:1","port":3000}`))
	req.Header.Set("Authorization", "Bearer "+plaintext)
	req.Header.Set("User-Agent", "levelrail-cli/v1.4.0")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create app status = %d, want %d, body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	entries := listAuditLog(t, rt, cookie)
	var found *auditLogEntryResource
	for i := range entries {
		if entries[i].Path == "/api/v1/apps" && entries[i].Method == http.MethodPost && entries[i].ActorID == "tok_cli" {
			found = &entries[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("no audit entry recorded for the cli-attributed request, got %+v", entries)
	}
	if found.ClientKind != ClientKindCLI {
		t.Errorf("ClientKind = %q, want %q", found.ClientKind, ClientKindCLI)
	}
}

// TestAudit_ClientKind_Dashboard proves a request carrying a real
// browser's own User-Agent (what the web dashboard's fetch() calls send,
// since browsers block JS from overriding it) is recorded with
// client_kind "dashboard".
func TestAudit_ClientKind_Dashboard(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	req := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps", `{"name":"dashapp","image":"levelrail/dashapp:1","port":3000}`)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create app status = %d, want %d, body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	entries := listAuditLog(t, rt, cookie)
	var found *auditLogEntryResource
	for i := range entries {
		if entries[i].Path == "/api/v1/apps" && entries[i].Method == http.MethodPost {
			found = &entries[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("no audit entry recorded for the browser-shaped request, got %+v", entries)
	}
	if found.ClientKind != ClientKindDashboard {
		t.Errorf("ClientKind = %q, want %q", found.ClientKind, ClientKindDashboard)
	}
}

// TestHandlePurgeAuditLog_RequiresRoot proves POST /api/v1/audit-log/purge
// shares the read route's own AbilityRoot gate.
func TestHandlePurgeAuditLog_RequiresRoot(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()

	const plaintext = "read-only-token-purge" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(ctx, store.APIToken{
		ID: "tok_ro_purge", Name: "read only", TokenHash: hashToken(plaintext), Abilities: []string{AbilityRead}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed token: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/audit-log/purge", nil)
	req.Header.Set("Authorization", "Bearer "+plaintext)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d: a read-scoped token must not purge the audit log", rec.Code, http.StatusForbidden)
	}
}

// TestHandlePurgeAuditLog_DeletesOldEntriesOnly proves the purge endpoint
// removes only entries older than the configured retention window,
// leaving recent ones (including the purge request's own audit entry)
// intact.
func TestHandlePurgeAuditLog_DeletesOldEntriesOnly(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	rt.auditLogRetention = 24 * time.Hour

	old := store.AuditEntry{
		ID: "aud_purge_old", ActorType: "session", ActorID: "user_seed", ActorName: "seed",
		Ability: AbilityWrite, Method: http.MethodPost, Path: "/api/v1/apps", StatusCode: http.StatusCreated,
		RemoteAddr: "127.0.0.1", CreatedAt: store.FormatAuditTime(time.Now().Add(-30 * 24 * time.Hour)), ClientKind: ClientKindAPI,
	}
	if err := db.SaveAuditEntry(ctx, old); err != nil {
		t.Fatalf("seed old entry: %v", err)
	}

	recent := store.AuditEntry{
		ID: "aud_purge_recent", ActorType: "session", ActorID: "user_seed", ActorName: "seed",
		Ability: AbilityWrite, Method: http.MethodPost, Path: "/api/v1/apps", StatusCode: http.StatusCreated,
		RemoteAddr: "127.0.0.1", CreatedAt: store.FormatAuditTime(time.Now().Add(-1 * time.Hour)), ClientKind: ClientKindAPI,
	}
	if err := db.SaveAuditEntry(ctx, recent); err != nil {
		t.Fatalf("seed recent entry: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/audit-log/purge", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("purge status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var got purgeAuditLogResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode purge response: %v", err)
	}
	if got.Deleted != 1 {
		t.Fatalf("Deleted = %d, want 1", got.Deleted)
	}

	remaining, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatalf("ListAuditEntries: %v", err)
	}
	for _, e := range remaining {
		if e.ID == "aud_purge_old" {
			t.Errorf("aud_purge_old should have been purged, still present: %+v", e)
		}
	}
	foundRecent := false
	for _, e := range remaining {
		if e.ID == "aud_purge_recent" {
			foundRecent = true
		}
	}
	if !foundRecent {
		t.Errorf("aud_purge_recent should have survived the purge, remaining = %+v", remaining)
	}
}

// TestAuditLogRoute_CSVExport_RequiresRoot proves the CSV export shares
// the JSON endpoint's own AbilityRoot gate rather than a looser one.
func TestAuditLogRoute_CSVExport_RequiresRoot(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()

	const plaintext = "read-only-token-csv" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(ctx, store.APIToken{
		ID: "tok_ro_csv", Name: "read only", TokenHash: hashToken(plaintext), Abilities: []string{AbilityRead}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed token: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/audit-log?format=csv", nil)
	req.Header.Set("Authorization", "Bearer "+plaintext)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d: a read-scoped token must not reach the audit log csv export", rec.Code, http.StatusForbidden)
	}
}

func TestHandleListAuditLog_InvalidLimit(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/audit-log?limit=not-a-number", ""))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestHandleListAuditLog_InvalidBefore(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/audit-log?before=not-a-timestamp", ""))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestHandlePurgeAuditLog_Error(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rt.auditLog = &mockAuditStore{returnedError: errors.New("mock db error")}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/audit-log/purge", ""))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
}

func TestAuditLogRoute_CSVExportAgentColumns(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveAuditEntry(context.Background(), store.AuditEntry{
		ID: "aud_agent", ActorType: "token", ActorID: "tok_1", Method: http.MethodPost, Path: "/api/v1/agent-probe",
		StatusCode: http.StatusOK, AgentName: "=cmd", AgentClient: "mcp/1.0", OnBehalfOf: "user:u1", Action: "mcp.tool_call",
	}); err != nil {
		t.Fatalf("seed audit entry: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/audit-log?format=csv&path="+url.QueryEscape("/api/v1/agent-probe"), ""))
	rows, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("len(rows) = %d, want 2, got %v", len(rows), rows)
	}
	want := []string{"'=cmd", "mcp/1.0", "user:u1", "mcp.tool_call"}
	if got := rows[1][11:]; !reflect.DeepEqual(got, want) {
		t.Errorf("agent columns = %v, want %v", got, want)
	}
}

func TestCSVSafe(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"", ""},
		{"root", "root"},
		{"/api/v1/apps", "/api/v1/apps"},
		{`=HYPERLINK("http://evil","x")`, `'=HYPERLINK("http://evil","x")`},
		{"+1+1", "'+1+1"},
		{"-2+3", "'-2+3"},
		{"@SUM(A1)", "'@SUM(A1)"},
		{"\tcmd", "'\tcmd"},
	}
	for _, tt := range tests {
		if got := csvSafe(tt.in); got != tt.want {
			t.Errorf("csvSafe(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestCallAuditedKeepsRowOnPanic(t *testing.T) {
	rt, db := newTestRouter(t)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("panic was swallowed")
			}
		}()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/panic", nil)
		rt.callAudited(httptest.NewRecorder(), r, AbilityDeploy, "token", "tok-panic", "panic", func(http.ResponseWriter, *http.Request) {
			panic("boom")
		})
	}()
	rows, err := db.ListAuditEntries(context.Background(), 10, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].StatusCode != http.StatusInternalServerError {
		t.Fatalf("rows = %+v, want one with status 500", rows)
	}
}
