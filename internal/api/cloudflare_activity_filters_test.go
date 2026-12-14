package api

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const activityOtherZone = "fedcba9876543210fedcba9876543210"

type activityFixture struct {
	rt     *Router
	db     *store.DB
	cookie *http.Cookie
}

// newActivityFixture seeds five local rows across two zones and a view-only member token.
func newActivityFixture(t *testing.T) (activityFixture, string) {
	t.Helper()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	add := func(id, actor, action, zone, detail string, ago time.Duration) {
		e := store.AuditEntry{ID: id, ActorType: "session", ActorName: actor, Ability: AbilityRoot, Method: "POST", Path: "/api/v1/cloudflare/zones/" + zone + "/dns",
			StatusCode: 200, CreatedAt: store.FormatAuditTime(now.Add(-ago)), ClientKind: "api", Action: action, Detail: detail}
		if err := db.SaveAuditEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	add("aud_1", "alice@example.com", "cloudflare.dns.create", testZone, `{"name":"a.example.com"}`, 5*time.Minute)
	add("aud_2", "bob@example.com", "cloudflare.dns.update", testZone, `{"name":"=cmd|calc","result":"failed"}`, 4*time.Minute)
	add("aud_3", "alice@example.com", "cloudflare.dns.delete", activityOtherZone, `{"name":"hidden.example.com"}`, 3*time.Minute)
	add("aud_4", "bob@example.com", "cloudflare.dns.create", testZone, `{"name":"c.example.com"}`, 2*time.Minute)
	add("aud_5", "alice@example.com", "cloudflare.dns.update", testZone, `{"name":"d.example.com"}`, time.Minute)
	if err := db.CreateUser(ctx, store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{"read"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	const plain = "activity-member-token"
	if err := rt.tokens.SaveAPIToken(ctx, store.APIToken{ID: "tok_act", Name: "t", TokenHash: hashToken(plain), Abilities: []string{AbilityRead}, OwnerUserID: "member"}); err != nil {
		t.Fatal(err)
	}
	grant := store.CloudflareGrant{ID: "cfg_act", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "account", Actions: []string{store.CloudflareActionView}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}
	if err := db.CreateCloudflareGrant(ctx, grant); err != nil {
		t.Fatal(err)
	}
	deny := `{"Statement":[{"Effect":"Deny","Action":["read"],"Resource":["cloudflare:account/zone:` + activityOtherZone + `"]}]}`
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_act_deny", Name: "deny", Document: deny}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_act_deny", "pol_act_deny", store.PrincipalTypeUser, "member"); err != nil {
		t.Fatal(err)
	}
	return activityFixture{rt: rt, db: db, cookie: cookie}, plain
}

func (f activityFixture) asRoot(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return doPolicy(t, f.rt, f.cookie, method, path, body)
}

func (f activityFixture) asMember(method, path, token string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, bearerRequest(method, path, "", token))
	return rec
}

type cfActivityPage struct {
	Items []struct {
		ID     string `json:"id"`
		By     string `json:"by"`
		Action string `json:"action"`
		ZoneID string `json:"zone_id"`
		Result string `json:"result"`
	} `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

func decodeActivityPage(t *testing.T, rec *httptest.ResponseRecorder) cfActivityPage {
	t.Helper()
	var p cfActivityPage
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &p) != nil {
		t.Fatalf("activity page: %d %s", rec.Code, rec.Body)
	}
	return p
}

func (p cfActivityPage) ids() string {
	var s []string
	for _, it := range p.Items {
		s = append(s, strings.TrimPrefix(it.ID, "a_"))
	}
	return strings.Join(s, ",")
}

func TestCloudflareActivityVisibilityAndByHiding(t *testing.T) {
	f, tok := newActivityFixture(t)
	const base = "/api/v1/cloudflare/activity?source=local"

	root := decodeActivityPage(t, f.asRoot(t, http.MethodGet, base, ""))
	if root.ids() != "aud_5,aud_4,aud_3,aud_2,aud_1" || root.Items[0].By != "alice@example.com" || root.Items[3].Result != "failed" || root.Items[0].ZoneID != testZone {
		t.Fatalf("root sees every row with actors: %+v", root)
	}
	if got := decodeActivityPage(t, f.asRoot(t, http.MethodGet, base+"&by=BOB", "")).ids(); got != "aud_4,aud_2" {
		t.Fatalf("root by filter %q", got)
	}

	member := decodeActivityPage(t, f.asMember(http.MethodGet, base, tok))
	if member.ids() != "aud_5,aud_4,aud_2,aud_1" {
		t.Fatalf("the denied zone row must be left out: %q", member.ids())
	}
	for _, it := range member.Items {
		if it.By != "" {
			t.Fatalf("by must be blank without edge.write: %+v", it)
		}
	}
	if got := decodeActivityPage(t, f.asMember(http.MethodGet, base+"&by=bob", tok)).ids(); got != "aud_5,aud_4,aud_2,aud_1" {
		t.Fatalf("by filter must be ignored without edge.write, got %q", got)
	}
	if got := decodeActivityPage(t, f.asMember(http.MethodGet, base+"&actor=bob", tok)).ids(); got != "aud_5,aud_4,aud_2,aud_1" {
		t.Fatalf("the actor alias must be gated too, got %q", got)
	}

	if got := decodeActivityPage(t, f.asRoot(t, http.MethodGet, base+"&zone="+activityOtherZone+"&result=ok&action=DELETE", "")).ids(); got != "aud_3" {
		t.Fatalf("zone, result and action filters %q", got)
	}
	if got := decodeActivityPage(t, f.asRoot(t, http.MethodGet, base+"&result=failed", "")).ids(); got != "aud_2" {
		t.Fatalf("result filter %q", got)
	}
	empty := f.asRoot(t, http.MethodGet, base+"&action=nothing-matches", "")
	if !strings.Contains(empty.Body.String(), `"items":[]`) || !strings.Contains(empty.Body.String(), `"next_cursor":null`) {
		t.Fatalf("empty page must use [] and null: %s", empty.Body)
	}
	if rec := f.asRoot(t, http.MethodGet, base+"&result=bogus", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad result %d", rec.Code)
	}

	if rec := f.asMember(http.MethodGet, "/api/v1/cloudflare/activity/a_aud_3", tok); rec.Code != http.StatusNotFound {
		t.Fatalf("a hidden zone detail must be 404, got %d %s", rec.Code, rec.Body)
	}
	rec := f.asMember(http.MethodGet, "/api/v1/cloudflare/activity/a_aud_1", tok)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "alice@example.com") {
		t.Fatalf("detail must hide the actor: %d %s", rec.Code, rec.Body)
	}
}

func TestCloudflareActivityCursorPaging(t *testing.T) {
	f, _ := newActivityFixture(t)
	const base = "/api/v1/cloudflare/activity?source=local&limit=2"
	var seen []string
	cursor := ""
	for i := 0; i < 5; i++ {
		path := base
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		p := decodeActivityPage(t, f.asRoot(t, http.MethodGet, path, ""))
		seen = append(seen, p.ids())
		if p.NextCursor == nil {
			break
		}
		cursor = *p.NextCursor
	}
	if got := strings.Join(seen, "|"); got != "aud_5,aud_4|aud_3,aud_2|aud_1" {
		t.Fatalf("pages %q", got)
	}
	if rec := f.asRoot(t, http.MethodGet, base+"&cursor=!!", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad cursor %d", rec.Code)
	}
}

func TestCloudflareActivityExportEscapesFormulas(t *testing.T) {
	f, tok := newActivityFixture(t)
	rec := f.asRoot(t, http.MethodGet, "/api/v1/cloudflare/activity/export?format=csv&source=local&zone="+testZone, "")
	rows, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil || rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("csv export %d %v", rec.Code, err)
	}
	if len(rows) != 5 || strings.Join(rows[0], ",") != "id,at,by,action,target,zone_id,result" {
		t.Fatalf("csv rows %v", rows)
	}
	var formula bool
	for _, row := range rows[1:] {
		formula = formula || row[4] == "'=cmd|calc"
		if strings.HasPrefix(row[4], "=") {
			t.Fatalf("an unescaped formula cell: %v", row)
		}
	}
	if !formula {
		t.Fatalf("the formula cell should carry a leading quote: %v", rows)
	}

	nd := f.asMember(http.MethodGet, "/api/v1/cloudflare/activity/export?format=ndjson&source=local", tok)
	lines := strings.Split(strings.TrimSpace(nd.Body.String()), "\n")
	if nd.Code != http.StatusOK || len(lines) != 4 || !strings.HasPrefix(nd.Header().Get("Content-Type"), "application/x-ndjson") {
		t.Fatalf("ndjson export %d %d lines", nd.Code, len(lines))
	}
	for _, l := range lines {
		var row map[string]string
		if json.Unmarshal([]byte(l), &row) != nil || row["by"] != "" || row["zone_id"] == activityOtherZone {
			t.Fatalf("ndjson line leaks: %s", l)
		}
	}
	if bad := f.asRoot(t, http.MethodGet, "/api/v1/cloudflare/activity/export?format=xml", ""); bad.Code != http.StatusBadRequest {
		t.Fatalf("bad format %d", bad.Code)
	}
}

func TestCloudflareActivitySavedFilterOwnershipAndMax(t *testing.T) {
	f, tok := newActivityFixture(t)
	const path = "/api/v1/cloudflare/activity/filters"
	body := `{"name":"Failed DNS","query":{"zone":"","action":"dns","by":"","result":"failed","since_days":7}}`

	if rec := f.asRoot(t, http.MethodGet, path, ""); !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("empty list must be []: %s", rec.Body)
	}
	rec := f.asRoot(t, http.MethodPost, path, body)
	var made struct {
		ID    string `json:"id"`
		Query struct {
			Result    string `json:"result"`
			SinceDays int    `json:"since_days"`
		} `json:"query"`
	}
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &made) != nil || made.ID == "" || made.Query.Result != "failed" || made.Query.SinceDays != 7 {
		t.Fatalf("create %d %s", rec.Code, rec.Body)
	}
	if rec := f.asRoot(t, http.MethodPost, path, `{"name":"","query":{}}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("blank name %d", rec.Code)
	}
	if rec := f.asMember(http.MethodGet, path, tok); !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("another user must not see it: %s", rec.Body)
	}
	if rec := f.asMember(http.MethodDelete, path+"/"+made.ID, tok); rec.Code != http.StatusNotFound {
		t.Fatalf("another user's id must be 404, got %d", rec.Code)
	}
	if rec := f.asRoot(t, http.MethodGet, path, ""); !strings.Contains(rec.Body.String(), made.ID) {
		t.Fatalf("the filter must survive a foreign delete: %s", rec.Body)
	}
	if rec := f.asRoot(t, http.MethodDelete, path+"/"+made.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("own delete %d", rec.Code)
	}

	for i := 0; i < 20; i++ {
		if rec := f.asRoot(t, http.MethodPost, path, fmt.Sprintf(`{"name":"f%d","query":{}}`, i)); rec.Code != http.StatusCreated {
			t.Fatalf("filter %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	over := f.asRoot(t, http.MethodPost, path, `{"name":"one too many","query":{}}`)
	if over.Code != http.StatusConflict || !strings.Contains(over.Body.String(), "limit_reached") {
		t.Fatalf("over the max: %d %s", over.Code, over.Body)
	}
}

func TestCloudflareActivityInputChecks(t *testing.T) {
	f, _ := newActivityFixture(t)
	cases := map[string]string{
		"control in zone":   "zone=a%0Ab",
		"control in action": "action=x%00y",
		"control in by":     "by=a%1Fb",
		"since after until": "since=2030-01-02T00:00:00Z&until=2030-01-01T00:00:00Z",
	}
	for name, qs := range cases {
		for _, base := range []string{"/api/v1/cloudflare/activity?", "/api/v1/cloudflare/activity/export?"} {
			if rec := f.asRoot(t, http.MethodGet, base+qs, ""); rec.Code != http.StatusBadRequest {
				t.Errorf("%s on %s: status %d, want 400", name, base, rec.Code)
			}
		}
	}
	body := `{"name":"n","query":{"zone":"z\u0007"}}`
	if rec := f.asRoot(t, http.MethodPost, "/api/v1/cloudflare/activity/filters", body); rec.Code != http.StatusBadRequest {
		t.Errorf("saved filter with control char: status %d, want 400", rec.Code)
	}
}

func TestCloudflareActivityPageBoundaryCut(t *testing.T) {
	f, _ := newActivityFixture(t)
	ctx := t.Context()
	// An old sync run must not slip into a page whose audit source was cut short by the batch size.
	id, err := f.db.StartHubSyncRun(ctx, cloudflareScope(), "batch", "full", time.Now().UTC().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	q := cloudflareActivityQuery{areas: map[string]bool{}, localOnly: true}
	items, more, _ := f.rt.collectCloudflareActivity(ctx, q, 2)
	if !more || len(items) != 2 {
		t.Fatalf("more=%v items=%d, want more with the two newest audit rows", more, len(items))
	}
	for _, it := range items {
		if it.ID == "s_"+id {
			t.Fatalf("sync run %s listed before audit rows that were never fetched", it.ID)
		}
	}
}

func TestCloudflareActivityScanCeilingSetsCursor(t *testing.T) {
	f, tok := newActivityFixture(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	// More hidden-zone rows than one chunk, newest, then nothing the member may see until the cap.
	for i := range cloudflareActivityListChunk + 50 {
		e := store.AuditEntry{ID: fmt.Sprintf("hid_%04d", i), ActorType: "session", ActorName: "x", Ability: AbilityRoot, Method: "POST",
			Path: "/api/v1/cloudflare/zones/" + activityOtherZone + "/dns", StatusCode: 200, ClientKind: "api", Action: "cloudflare.dns.update",
			CreatedAt: store.FormatAuditTime(now.Add(time.Hour - time.Duration(i)*time.Millisecond))}
		if err := f.db.SaveAuditEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	page := decodeActivityPage(t, f.asMember(http.MethodGet, "/api/v1/cloudflare/activity?limit=1", tok))
	if page.NextCursor == nil {
		t.Fatal("scan hit its ceiling but next_cursor is null, so the caller would stop early")
	}
}

func TestCloudflareActivityExportTruncationMarker(t *testing.T) {
	f, _ := newActivityFixture(t)
	env := map[string]string{"APP_CLOUDFLARE_ACTIVITY_EXPORT_MAX_ROWS": "100"}
	f.rt.runtimeSettings = runtimesettings.New(f.db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	now := time.Now().UTC().Truncate(time.Second)
	for i := range 110 {
		e := store.AuditEntry{ID: fmt.Sprintf("aud_bulk_%03d", i), ActorType: "session", ActorName: "alice@example.com", Ability: AbilityRoot, Method: "POST",
			Path: "/api/v1/cloudflare/zones/" + testZone + "/dns", StatusCode: 200, CreatedAt: store.FormatAuditTime(now.Add(-time.Hour - time.Duration(i)*time.Second)),
			ClientKind: "api", Action: "cloudflare.dns.create", Detail: `{"name":"#bulk.example.com"}`}
		if err := f.db.SaveAuditEntry(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}
	base := "/api/v1/cloudflare/activity/export?source=local&zone=" + testZone
	nd := f.asRoot(t, http.MethodGet, base+"&format=ndjson", "")
	lines := strings.Split(strings.TrimSpace(nd.Body.String()), "\n")
	if len(lines) != 101 || lines[100] != `{"truncated":true,"reason":"row_cap"}` {
		t.Fatalf("ndjson %d lines, last %q", len(lines), lines[len(lines)-1])
	}
	cs := f.asRoot(t, http.MethodGet, base+"&format=csv", "")
	cr := csv.NewReader(cs.Body)
	cr.FieldsPerRecord = -1
	rows, err := cr.ReadAll()
	if err != nil || len(rows) != 102 {
		t.Fatalf("csv %d rows %v", len(rows), err)
	}
	if last := rows[len(rows)-1]; len(last) != 2 || last[0] != "# truncated" || last[1] != "row_cap" {
		t.Fatalf("csv marker %v", last)
	}
	if csvSafeCell("# truncated") == "# truncated" || csvSafeCell("#x") != "#x" {
		t.Fatal("only the exact marker text is escaped")
	}
}
