package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/store"
)

const composeVolumeYAML = "services:\n  db:\n    image: postgres:16\n    environment:\n      MODE: %s\n    volumes:\n      - data:/var/lib/data\nvolumes:\n  data: {}\n"
const composePlainYAML = "services:\n  web:\n    image: nginx:1\n    environment:\n      MODE: %s\n"

func composeWith(tpl, mode string) string { return strings.Replace(tpl, "%s", mode, 1) }

func TestComposeApplyPolicyGate(t *testing.T) {
	ctx := context.Background()
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	rt.serviceVolumeBackupHistory = db
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "bkt_1", Name: "bucket", Provider: store.BackupProviderR2, Endpoint: "https://r2.example.com", Bucket: "data", CreatedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	apply := func(app, body, query string) (int, string) {
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/"+app+"/compose"+query, body))
		return rec.Code, rec.Body.String()
	}
	// Seed before the rule exists, the way an older deploy would.
	if code, b := apply("vol", composeWith(composeVolumeYAML, "a"), ""); code != http.StatusOK {
		t.Fatalf("seed = %d %s", code, b)
	}
	setRule := func(mode string) {
		put := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/deploy-policies/org/org", `{"rules":{"require_recent_backup":{"mode":"`+mode+`"}}}`))
		if put.Code != http.StatusOK {
			t.Fatalf("put = %d %s", put.Code, put.Body)
		}
	}
	setRule("enforce")

	if code, b := apply("vol", composeWith(composeVolumeYAML, "a"), ""); code != http.StatusOK {
		t.Fatalf("no-op revision = %d %s", code, b)
	}
	code, b := apply("vol", composeWith(composeVolumeYAML, "b"), "")
	var body policyViolationBody
	_ = json.Unmarshal([]byte(b), &body)
	if code != http.StatusUnprocessableEntity || body.Code != policy.CodeViolation || len(body.Violations) == 0 || body.Violations[0].Code != policy.CodeBackupRequired {
		t.Fatalf("changed without backup = %d %s", code, b)
	}
	if code, b := apply("plain", composeWith(composePlainYAML, "a"), ""); code != http.StatusOK {
		t.Fatalf("app without volume = %d %s", code, b)
	}
	if code, b := apply("vol", composeWith(composeVolumeYAML, "b"), "?override_policy=true"); code != http.StatusBadRequest {
		t.Fatalf("override without reason = %d %s", code, b)
	}
	if code, b := apply("vol", composeWith(composeVolumeYAML, "b"), "?override_policy=true&override_policy_reason=hotfix&override_policy_codes=vol-db:policy_recent_backup_required"); code != http.StatusOK {
		t.Fatalf("override = %d %s", code, b)
	}

	setRule("warn")
	if code, b := apply("vol", composeWith(composeVolumeYAML, "c"), ""); code != http.StatusOK {
		t.Fatalf("warn mode = %d %s", code, b)
	}

	setRule("enforce")
	if code, _ := apply("vol", composeWith(composeVolumeYAML, "d"), ""); code != http.StatusUnprocessableEntity {
		t.Fatalf("enforce again = %d", code)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: "bh_1", ResourceKind: store.BackupResourceKindVolume, ServiceName: "vol-db", VolumeName: "data", TargetID: "bkt_1", ObjectKey: "k1", StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishBackupHistory(ctx, "bh_1", store.BackupStatusSucceeded, 10, "abc", "", now); err != nil {
		t.Fatal(err)
	}
	if code, b := apply("vol", composeWith(composeVolumeYAML, "d"), ""); code != http.StatusOK {
		t.Fatalf("after backup = %d %s", code, b)
	}
}

// Every service's violations are shown at once, and accepting one service's does not waive another's.
func TestComposeOverrideNamesServiceAndCode(t *testing.T) {
	rt, _, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	putScopePolicy(t, rt, cookie, "org", "org", `{"forbid_latest_tag":{"mode":"enforce"}}`)
	const file = "services:\n  a:\n    image: nginx:latest\n  b:\n    image: redis:latest\n"
	for codes, want := range map[string]int{
		"":                                  http.StatusUnprocessableEntity,
		"policy_latest_tag_forbidden":       http.StatusUnprocessableEntity,
		"two-a:policy_latest_tag_forbidden": http.StatusUnprocessableEntity,
		"two-a:policy_latest_tag_forbidden,two-b:policy_latest_tag_forbidden": http.StatusOK,
	} {
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/two/compose?override_policy=true&override_policy_reason=hotfix&override_policy_codes="+codes, file))
		var body policyViolationBody
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != want || want != http.StatusOK && (len(body.Violations) != 2 || body.Violations[0].Service != "two-a" || body.Violations[1].Service != "two-b") {
			t.Errorf("codes %q = %d %s", codes, rec.Code, rec.Body)
		}
	}
}
