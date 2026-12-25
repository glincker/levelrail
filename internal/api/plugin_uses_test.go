package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/pluginuses"
	"github.com/glincker/levelrail/internal/store"
)

func TestPluginUsesAndRefusedRemoval(t *testing.T) {
	rt, db, admin := pluginRouter(t)
	adb := newTestAlertingDB(t)
	rt.notificationChannels, rt.alertRules, rt.deployNotifyTargets = adb, adb, adb
	seedPluginRecord(t, db, "example")
	seedNotificationChannel(t, adb, "chn_1", alerting.NotifyKind("plugin:example"), "s3cret-value")

	uses := serveMobile(rt, authedRequest(t, admin, http.MethodGet, "/api/v1/plugin-uses/example", ""))
	if uses.Code != http.StatusOK || strings.Contains(uses.Body.String(), "s3cret-value") {
		t.Fatalf("uses = %d %s", uses.Code, uses.Body.String())
	}
	var rep pluginuses.Report
	if err := json.Unmarshal(uses.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.InUse || len(rep.Channels) != 1 || len(rep.NotChecked) != 0 || rep.Fingerprint == "" {
		t.Fatalf("report = %+v", rep)
	}

	for _, q := range []string{"?if_unused=true", "?confirm_uses=stale"} {
		for _, c := range []struct{ method, path string }{
			{http.MethodDelete, "/api/v1/plugins/example"},
			{http.MethodPost, "/api/v1/plugins/example/disable"},
		} {
			if rec := serveMobile(rt, authedRequest(t, admin, c.method, c.path+q, "")); rec.Code != http.StatusConflict {
				t.Errorf("%s %s%s = %d %s, want 409", c.method, c.path, q, rec.Code, rec.Body.String())
			}
		}
	}
	rec := serveMobile(rt, authedRequest(t, admin, http.MethodDelete, "/api/v1/plugins/example?confirm_uses="+rep.Fingerprint, ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("confirmed remove = %d %s", rec.Code, rec.Body.String())
	}
}

func seedPluginRecord(t *testing.T, db *store.DB, name string) {
	t.Helper()
	if err := plugin.NewSQLStore(db).InsertPlugin(t.Context(), plugin.Record{
		Name: name, Version: "1.0.0", Kind: plugin.KindNotificationChannel, Manifest: pluginManifest(name), State: plugin.StateDisabled,
	}); err != nil {
		t.Fatalf("seed plugin: %v", err)
	}
}
