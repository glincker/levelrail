package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/datamigrate"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func fetchFeed(t *testing.T, rt *Router, req *http.Request) []attention.Item {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("feed status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var out attentionFeedResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode feed: %v", err)
	}
	return out.Items
}

func mintExpiringToken(t *testing.T, rt *Router, cookie *http.Cookie, name string, days int) {
	t.Helper()
	body := `{"name":"` + name + `","abilities":["read"],"expires_in_days":` + strconv.Itoa(days) + `}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/auth/tokens", body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("mint %q = %d, body = %s", name, rec.Code, rec.Body.String())
	}
}

// subjectsOfKind returns the token names inside the grouped row of a kind.
func subjectsOfKind(items []attention.Item) []string {
	var out []string
	for _, it := range items {
		if it.Kind == attention.KindTokenExpiring && it.Params["names"] != "" {
			out = append(out, strings.Split(it.Params["names"], ",")...)
		}
	}
	return out
}

func TestAttentionFeed_TokenVisibility(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	reader := storeUserWithAbilitiesForTest(t, db, "reader@example.com", []string{AbilityRead, AbilityWrite})
	readerCookie := sessionCookieForTest(t, rt, reader.ID)

	mintExpiringToken(t, rt, admin, "admin-ci", 2)
	mintExpiringToken(t, rt, readerCookie, "reader-ci", 3)
	mintExpiringToken(t, rt, admin, "admin-far", 9)
	readOnly := mintTokenAs(t, rt, admin, "read-only")

	tests := []struct {
		name string
		req  *http.Request
		want []string
	}{
		{"root session sees every owner's tokens", authedRequest(t, admin, http.MethodGet, "/api/v1/attention/feed", ""), []string{"admin-ci", "reader-ci"}},
		{"user session sees only its own", authedRequest(t, readerCookie, http.MethodGet, "/api/v1/attention/feed", ""), []string{"reader-ci"}},
		{"read-only token gets the feed without token items", bearerRequest(http.MethodGet, "/api/v1/attention/feed", "", readOnly.Token), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := subjectsOfKind(fetchFeed(t, rt, tt.req))
			if len(got) != len(tt.want) {
				t.Fatalf("expiring tokens = %v, want %v", got, tt.want)
			}
			for _, w := range tt.want {
				found := false
				for _, g := range got {
					found = found || g == w
				}
				if !found {
					t.Errorf("missing %q in %v", w, got)
				}
			}
		})
	}

	anon := httptest.NewRecorder()
	rt.Handler().ServeHTTP(anon, httptest.NewRequest(http.MethodGet, "/api/v1/attention/feed", nil))
	if anon.Code != http.StatusUnauthorized {
		t.Errorf("anonymous feed = %d, want 401", anon.Code)
	}
}

func TestAttentionFeed_ItemShape(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	mintExpiringToken(t, rt, admin, "ci", 2)
	items := withoutAnnouncementOptIn(fetchFeed(t, rt, authedRequest(t, admin, http.MethodGet, "/api/v1/attention/feed", "")))
	if len(items) != 1 {
		t.Fatalf("items = %+v, want one", items)
	}
	it := items[0]
	if it.ID == "" || it.Severity != attention.Warning || it.Title == "" || it.Action == "" || it.Link != "/settings/tokens" {
		t.Errorf("item = %+v, want id, warning, title, action and a tokens link", it)
	}
	for _, field := range []string{it.ID, it.Title, it.Detail, it.Action, it.Link} {
		if strings.ContainsAny(field, "\u2014\u2013") {
			t.Errorf("dash in copy %q", field)
		}
	}
}

func withoutAnnouncementOptIn(items []attention.Item) []attention.Item {
	var out []attention.Item
	for _, it := range items {
		if it.Kind != attentionKindAnnouncementOptIn {
			out = append(out, it)
		}
	}
	return out
}

func hasAnnouncementOptIn(items []attention.Item) bool {
	return len(withoutAnnouncementOptIn(items)) != len(items)
}

// The opt-in prompt is a root-only question about fetching the feed, shown until it is answered.
func TestAttentionFeed_AnnouncementOptInIsRootOnly(t *testing.T) {
	rt, db := newTestRouter(t)
	root := loginTestSession(t, rt, db)
	admin := sessionCookieForTest(t, rt, storeUserWithAbilitiesForTest(t, db, "admin@example.com", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive, AbilityDeploy}).ID)
	viewer := sessionCookieForTest(t, rt, storeUserWithAbilitiesForTest(t, db, "viewer@example.com", []string{AbilityRead}).ID)
	feed := func(c *http.Cookie) []attention.Item {
		return fetchFeed(t, rt, authedRequest(t, c, http.MethodGet, "/api/v1/attention/feed", ""))
	}

	if !hasAnnouncementOptIn(feed(root)) {
		t.Error("root must see the opt-in item while the setting is unanswered")
	}
	if hasAnnouncementOptIn(feed(admin)) {
		t.Error("a non-root admin must not see the opt-in item")
	}
	if hasAnnouncementOptIn(feed(viewer)) {
		t.Error("a viewer must not see the opt-in item")
	}

	if _, err := rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyAnnouncements, json.RawMessage(`"off"`), "test"); err != nil {
		t.Fatal(err)
	}
	if hasAnnouncementOptIn(feed(root)) {
		t.Error("root must not see the opt-in item once the setting is answered")
	}
}

func TestDataCopyAttentionItem(t *testing.T) {
	now := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	window := 14 * 24 * time.Hour
	failedAt := now.Add(-time.Hour)
	raw := `dump of the source failed: docker: exec [sh -c export PGHOST="$SRC_HOST" exec pg_dump] in abc: exited 1: pg_dump: error: connection to server at "72.61.8.70", port 5432 failed: timeout expired`
	tests := []struct {
		name        string
		imp         store.DatabaseDataImport
		lastRestore time.Time
		want        bool
		state       string
	}{
		{"latest attempt failed", store.DatabaseDataImport{Status: store.DataImportFailed, Reason: raw, StartedAt: failedAt.Add(-time.Minute), FinishedAt: failedAt}, time.Time{}, true, "failed"},
		{"failed then restored", store.DatabaseDataImport{Status: store.DataImportFailed, Reason: raw, StartedAt: failedAt.Add(-time.Minute), FinishedAt: failedAt}, failedAt.Add(time.Minute), false, ""},
		{"restore older than failure", store.DatabaseDataImport{Status: store.DataImportFailed, Reason: raw, StartedAt: failedAt.Add(-time.Minute), FinishedAt: failedAt}, failedAt.Add(-time.Hour), true, "failed"},
		{"failed then verified", store.DatabaseDataImport{Status: store.DataImportVerified, StartedAt: failedAt}, time.Time{}, false, ""},
		{"old failure", store.DatabaseDataImport{Status: store.DataImportFailed, Reason: raw, StartedAt: now.Add(-20 * 24 * time.Hour), FinishedAt: now.Add(-20 * 24 * time.Hour)}, time.Time{}, false, ""},
		{"retry in progress", store.DatabaseDataImport{Status: store.DataImportCopying, StartedAt: now.Add(-time.Minute)}, time.Time{}, false, ""},
		{"copying stalled", store.DatabaseDataImport{Status: store.DataImportCopying, StartedAt: now.Add(-48 * time.Hour)}, time.Time{}, true, "stalled"},
		{"failed without times", store.DatabaseDataImport{Status: store.DataImportFailed, Reason: "auth failed"}, time.Time{}, true, "failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			it, ok := dataCopyAttentionItem("main", tt.imp, now, window, tt.lastRestore)
			if ok != tt.want {
				t.Fatalf("ok = %v, want %v", ok, tt.want)
			}
			if ok && (it.Params["state"] != tt.state || it.Kind != attention.KindDataCopy || it.Link != "/databases/main") {
				t.Errorf("item = %+v", it)
			}
		})
	}
}

func TestDataCopyAttentionItem_HumanisedAndRedacted(t *testing.T) {
	now := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	imp := store.DatabaseDataImport{
		Status: store.DataImportFailed, StartedAt: now.Add(-time.Hour), FinishedAt: now.Add(-time.Hour),
		Reason: `dump failed: exec [sh -c export SRC_PASSWORD=hunter2 exec pg_dump]: connection to server at "72.61.8.70", port 5432 failed: timeout expired`,
	}
	it, ok := dataCopyAttentionItem("geokit", imp, now, 14*24*time.Hour, time.Time{})
	if !ok {
		t.Fatal("want item")
	}
	if strings.Contains(it.Detail, "exec [sh") || !strings.Contains(it.Detail, "72.61.8.70:5432") {
		t.Errorf("detail not humanised: %q", it.Detail)
	}
	for k, v := range it.Params {
		if strings.Contains(v, "hunter2") {
			t.Errorf("param %s leaks the password: %q", k, v)
		}
	}
	if it.Params["technical"] == "" || it.Params["code"] != datamigrate.FailureTimeout {
		t.Errorf("params = %+v", it.Params)
	}
	if !strings.HasPrefix(it.ID, "data_copy:geokit:") {
		t.Errorf("id = %q", it.ID)
	}
}

func TestDeviceExpiry_NotifiesOptedInChannelsWithoutCode(t *testing.T) {
	db := openTestDB(t)
	adb := newTestAlertingDB(t)
	notifier := &recordingNotifier{done: make(chan struct{}, 4)}
	rt := NewRouter(nil, testBrand(), db,
		WithNotificationChannels(adb), WithDeviceLoginNotifier(notifier), WithDashboardURL("https://panel.example.com"))

	ctx := context.Background()
	for i, ch := range []alerting.NotificationChannel{
		{NotifyDeviceLoginExpired: true},
		{NotifyDeviceLogin: true},
		{},
	} {
		id, err := alerting.NewNotificationChannelID()
		if err != nil {
			t.Fatal(err)
		}
		ch.ID, ch.Name, ch.Kind = id, "c"+string(rune('a'+i)), alerting.NotifyGeneric
		ch.NotifyURL, ch.Enabled = "https://example.com/hook", true
		if err := adb.SaveNotificationChannel(ctx, ch); err != nil {
			t.Fatal(err)
		}
	}

	started := startDeviceAuth(t, rt, "laptop")
	select {
	case <-notifier.done:
	case <-time.After(3 * time.Second):
		t.Fatal("start did not notify the waiting-login channel")
	}
	expireDeviceRowForTest(t, db, started.UserCode, time.Now().Add(-time.Minute))
	if n, err := rt.SweepDeviceLoginExpiry(ctx, time.Now()); err != nil || n != 1 {
		t.Fatalf("sweep = %d, %v", n, err)
	}
	select {
	case <-notifier.done:
	case <-time.After(3 * time.Second):
		t.Fatal("expiry did not notify the opted-in channel")
	}
	time.Sleep(100 * time.Millisecond)
	notifier.mu.Lock()
	defer notifier.mu.Unlock()
	if len(notifier.texts) != 2 {
		t.Fatalf("notices = %d, want 2 (one waiting, one expired)", len(notifier.texts))
	}
	expired := notifier.texts[1]
	if strings.Contains(expired, started.UserCode) || strings.Contains(expired, started.DeviceCode) {
		t.Errorf("expiry notice leaked a code: %q", expired)
	}
	if !strings.Contains(expired, "expired") || !strings.Contains(expired, "https://panel.example.com/settings/cli-access") {
		t.Errorf("expiry notice = %q, want the expiry text and dashboard link", expired)
	}
}

func TestAttentionFeed_OverdueVolumeBackup(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	seedOverdueBackups(t, db)
	var got []string
	for _, it := range fetchFeed(t, rt, authedRequest(t, admin, http.MethodGet, "/api/v1/attention/feed", "")) {
		if it.Kind == attention.KindBackupOverdue {
			got = append(got, it.Params["resource"]+":"+it.ID)
		}
	}
	if strings.Join(got, " ") != ":backup_overdue:main volume:backup_overdue:web/data" {
		t.Fatalf("overdue items = %v", got)
	}
}
