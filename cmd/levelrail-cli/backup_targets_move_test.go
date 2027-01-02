package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

type moveFake struct {
	testFails    bool
	refuseVolume bool
	retainSet    string
	writes       map[string]map[string]any
	newTarget    string
	pitr         string
}

func (f *moveFake) serve(t *testing.T) *httptest.Server {
	t.Helper()
	f.writes = map[string]map[string]any{}
	gets := map[string]string{
		"/api/v1/backup-targets/old":             `{"id":"old","name":"old","provider":"aws","encrypt_dumps":true}`,
		"/api/v1/backup-targets/new":             f.newTarget,
		"/api/v1/databases/orders/pitr":          f.pitr,
		"/api/v1/databases/orders/oplog-capture": `{}`,
		"/api/v1/databases/other/pitr":           `{"base_backup_target_id":"old"}`,
		"/api/v1/databases/other/oplog-capture":  `{"target_id":"old"}`,
		"/api/v1/databases": `[{"name":"orders","backup_target_id":"old","backup_schedule":"0 1 * * *","backup_retain":7,"backup_retain_days":30,"backup_timezone":"Europe/Berlin"},
			{"name":"other","backup_target_id":"elsewhere","backup_schedule":"0 1 * * *"}]`,
		"/api/v1/backups/coverage":                         `{"resources":[{"kind":"volume","app_name":"web","name":"data"}]}`,
		"/api/v1/apps/web/volumes/data/backup-schedule":    `{"target_id":"old","schedule":"0 2 * * *","retain":3,"sqlite_path":"app.db","continuous":true,"paused":true}`,
		"/api/v1/apps":                                     `[{"name":"web"}]`,
		"/api/v1/compose":                                  `{"stacks":[{"app_id":"shop"}]}`,
		"/api/v1/apps/shop/compose-db-services":            `[{"service":"db","target_id":"old","schedule":"0 4 * * *","retain":5,"enabled":false}]`,
		"/api/v1/settings/runtime/" + moveRetainDefaultKey: `{"value":` + f.retainSet + `}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/backup-targets/new/test":
			if f.testFails {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = io.WriteString(w, `{"error":"bad credentials"}`)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && gets[r.URL.Path] != "":
			_, _ = io.WriteString(w, gets[r.URL.Path])
		case r.Method == http.MethodPut:
			if f.refuseVolume && strings.Contains(r.URL.Path, "/volumes/") {
				w.WriteHeader(http.StatusForbidden)
				_, _ = io.WriteString(w, `{"error":"not allowed"}`)
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.writes[r.URL.Path] = body
			echo := map[string]any{"paused": strings.Contains(r.URL.Path, "/volumes/"), "continuous": strings.Contains(r.URL.Path, "/volumes/")}
			for k, v := range body {
				echo[k] = v
			}
			_ = json.NewEncoder(w).Encode(echo)
		case r.Method == http.MethodGet:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"not found"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func runMove(t *testing.T, f *moveFake, extra ...string) (int, string, string) {
	t.Helper()
	if f.retainSet == "" {
		f.retainSet = "0"
	}
	if f.newTarget == "" {
		f.newTarget = `{"id":"new","name":"new","provider":"r2","encrypt_dumps":true}`
	}
	if f.pitr == "" {
		f.pitr = `{}`
	}
	srv := f.serve(t)
	var stdout, stderr bytes.Buffer
	args := append([]string{"backup-targets", "move", "old", "new", "--api-url", srv.URL}, extra...)
	code := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
	return code, stdout.String(), stderr.String()
}

func TestRun_BackupTargetsMove_DryRunListsOldValuesAndWritesNothing(t *testing.T) {
	f := &moveFake{}
	code, out, errOut := runMove(t, f, "--dry-run")
	if code != exitOK || len(f.writes) != 0 {
		t.Fatalf("exit = %d writes = %v stderr = %q", code, f.writes, errOut)
	}
	for _, want := range []string{"database orders", `"0 1 * * *"`, "volume web/data", "paused", "continuous", "compose database shop/db", "disabled", "base backups of database other", "oplog capture of database other", "Old backups stay"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "database other (") {
		t.Errorf("listed a schedule on another target:\n%s", out)
	}
}

func TestRun_BackupTargetsMove_OnlyTheTargetChanges(t *testing.T) {
	f := &moveFake{}
	code, out, errOut := runMove(t, f, "--yes")
	if code != exitOK {
		t.Fatalf("exit = %d stderr = %q\n%s", code, errOut, out)
	}
	want := map[string]string{
		"/api/v1/databases/orders/backup-schedule":                 `{"retain":7,"retain_days":30,"schedule":"0 1 * * *","target_id":"new","timezone":"Europe/Berlin"}`,
		"/api/v1/apps/web/volumes/data/backup-schedule":            `{"retain":3,"schedule":"0 2 * * *","sqlite_path":"app.db","target_id":"new"}`,
		"/api/v1/apps/shop/compose-db-services/db/backup-schedule": `{"enabled":false,"retain":5,"schedule":"0 4 * * *","target_id":"new"}`,
	}
	if len(f.writes) != len(want) {
		t.Fatalf("writes = %v", f.writes)
	}
	for path, body := range want {
		if got, _ := json.Marshal(f.writes[path]); string(got) != body {
			t.Errorf("%s = %s, want %s", path, got, body)
		}
	}
}

func TestRun_BackupTargetsMove_Refusals(t *testing.T) {
	tests := []struct {
		name  string
		fake  *moveFake
		args  []string
		wrote []string
		want  string
	}{
		{"failed test", &moveFake{testFails: true}, []string{"--yes"}, nil, "nothing was changed"},
		{"encryption downgrade", &moveFake{newTarget: plainTarget}, []string{"--yes"}, nil, "--allow-unencrypted"},
		{"no confirmation", &moveFake{}, nil, nil, "--yes"},
		{"one refused write", &moveFake{refuseVolume: true}, []string{"--yes"},
			[]string{"/api/v1/apps/shop/compose-db-services/db/backup-schedule", "/api/v1/databases/orders/backup-schedule"}, "not allowed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := runMove(t, tt.fake, tt.args...)
			if code == exitOK {
				t.Fatalf("exit = 0\n%s", out)
			}
			var got []string
			for path := range tt.fake.writes {
				got = append(got, path)
			}
			slices.Sort(got)
			if !slices.Equal(got, tt.wrote) {
				t.Errorf("writes = %v, want %v", got, tt.wrote)
			}
			if !strings.Contains(out+errOut, tt.want) {
				t.Errorf("missing %q: %s %s", tt.want, out, errOut)
			}
		})
	}
}

const plainTarget = `{"id":"new","name":"new","provider":"r2"}`

func TestRun_BackupTargetsMove_AllowUnencryptedAndPITR(t *testing.T) {
	f := &moveFake{newTarget: plainTarget}
	if code, out, errOut := runMove(t, f, "--yes", "--allow-unencrypted"); code != exitOK || len(f.writes) != 3 {
		t.Fatalf("exit = %d writes = %v %s %s", code, f.writes, out, errOut)
	}
	for _, provider := range []string{`"local"`, `"share"`, `"sftp"`, `"webdav"`, `"azure"`, `"custom","endpoint":"agent://n1"`} {
		f := &moveFake{newTarget: `{"id":"new","name":"new","encrypt_dumps":true,"provider":` + provider + `}`, pitr: `{"enabled":true}`}
		_, out, errOut := runMove(t, f, "--yes")
		if _, wrote := f.writes["/api/v1/databases/orders/backup-schedule"]; wrote || !strings.Contains(out, "plain S3") {
			t.Errorf("%s: PITR database not blocked: %s %s", provider, out, errOut)
		}
	}
	f = &moveFake{newTarget: `{"id":"new","name":"new","encrypt_dumps":true,"provider":"sftp"}`, pitr: `{"enabled":true,"base_backup_target_id":"s3"}`}
	if code, out, errOut := runMove(t, f, "--yes"); code != exitOK || len(f.writes) != 3 {
		t.Errorf("separate base target blocked: %d %s %s", code, out, errOut)
	}
}

func TestBlockUnsafeRetention_LocalBothWays(t *testing.T) {
	f := &moveFake{retainSet: "0", newTarget: plainTarget, pitr: `{}`}
	srv := f.serve(t)
	client := apiClientFromFlags("levelrail-cli-test", srv.URL, "", "", envMap())
	for _, tc := range []struct {
		from, to string
		blocked  bool
	}{{"local", "r2", true}, {"aws", "local", true}, {"local", "local", false}, {"aws", "r2", false}} {
		items := []moveItem{{Name: "none"}, {Name: "days", RetainDays: 5}}
		if err := blockUnsafeRetention(t.Context(), client, moveTarget(tc.from), moveTarget(tc.to), items); err != nil {
			t.Fatal(err)
		}
		if (items[0].Blocked != "") != tc.blocked || items[1].Blocked != "" {
			t.Errorf("%s to %s: items = %+v", tc.from, tc.to, items)
		}
	}
}

func TestBlockUnsafeRetention(t *testing.T) {
	f := &moveFake{retainSet: "5"}
	srv := f.serve(t)
	items := []moveItem{{Name: "keeps-all"}, {Name: "limited", Retain: 2}}
	client := apiClientFromFlags("levelrail-cli-test", srv.URL, "", "", envMap())
	if err := blockUnsafeRetention(t.Context(), client, moveTarget("aws"), moveTarget("r2"), items); err != nil {
		t.Fatal(err)
	}
	if items[0].Blocked == "" || items[1].Blocked != "" {
		t.Errorf("items = %+v", items)
	}
}

func moveTarget(provider string) apiclient.BackupTargetResource {
	return apiclient.BackupTargetResource{Provider: provider}
}
