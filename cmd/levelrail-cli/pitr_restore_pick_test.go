package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPickPITRBackup(t *testing.T) {
	target := time.Date(2026, 9, 2, 12, 0, 0, 0, time.UTC)
	older := pitrCandidate{"old", "2026-09-01T00:00:00Z", "2026-09-01T00:10:00Z"}
	newer := pitrCandidate{"new", "2026-09-02T00:00:00Z", "2026-09-02T00:10:00Z"}
	running := pitrCandidate{"run", "2026-09-02T11:55:00Z", "2026-09-02T12:05:00Z"}
	noFinish := pitrCandidate{"nofin", "2026-09-02T06:00:00Z", ""}
	twin := pitrCandidate{"twin", "2026-09-02T00:01:00Z", "2026-09-02T00:10:00Z"}
	for _, tc := range []struct {
		name    string
		all     []pitrCandidate
		want    string
		wantErr string
		cut     bool
	}{
		{name: "newest finished", all: []pitrCandidate{older, newer}, want: "new"},
		{name: "still running at target", all: []pitrCandidate{older, running}, want: "old"},
		{name: "none before target", all: []pitrCandidate{running}, wantErr: "no succeeded backup"},
		{name: "cut list", all: []pitrCandidate{running}, cut: true, wantErr: "--base-backup"},
		{name: "missing finish time", all: []pitrCandidate{newer, noFinish}, wantErr: "nofin"},
		{name: "tie", all: []pitrCandidate{newer, twin}, wantErr: "twin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := pickPITRBackup("cli", "main", tc.all, pitrWindow{}, target, tc.cut)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || got.ID != tc.want {
				t.Fatalf("got %q, %v, want %q", got.ID, err, tc.want)
			}
		})
	}
}

func TestRun_PITRRestorePicked(t *testing.T) {
	const (
		sqlStatus   = `{"engine":"postgres","restore_mode":"in_place","restore_modes":["in_place","new_database"],"enabled":true,"has_base_backup":true,"window_start":"2026-09-01T00:10:00Z","window_end":"2026-09-03T00:00:00Z"}`
		unreadable  = `{"engine":"postgres","restore_mode":"in_place","enabled":true,"window_error":"container is not running"}`
		mongoStatus = `{"engine":"mongodb","restore_mode":"in_place","restore_modes":["in_place","new_database"]}`
		capture     = `{"restore_available":true,"captured_start":"2026-09-02T00:00:00Z","captured_end":"2026-09-03T00:00:00Z","gaps":[{"from":"2026-09-01T10:00:00Z","to":"2026-09-02T00:00:00Z"}]}`
		bases       = `[{"id":"bb_run","status":"succeeded","started_at":"2026-09-02T11:55:00Z","finished_at":"2026-09-02T12:05:00Z"},{"id":"bb_old","status":"succeeded","started_at":"2026-09-01T00:00:00Z","finished_at":"2026-09-01T00:10:00Z"}]`
		dumps       = `[{"id":"bk_1","resource_kind":"database","status":"succeeded","started_at":"2026-09-02T01:00:00Z","finished_at":"2026-09-02T01:10:00Z"}]`
		at          = "2026-09-02T12:00:00Z"
		later       = `[{"id":"pitr_0","status":"succeeded","started_at":"2026-09-02T01:00:00Z","finished_at":"2026-09-02T01:05:00Z"}]`
	)
	for _, tc := range []struct {
		name       string
		status     string
		args       []string
		postStatus int
		wantCode   int
		wantPosted string
		wantOut    string
		restores   string
		drop       bool
	}{
		{name: "restore as with yes", status: sqlStatus, args: []string{"--target-time", at, "--restore-as", "copy", "--yes"}, wantCode: exitOK, wantPosted: "bb_old", wantOut: "REPLACED-not"},
		{name: "in place with confirm", status: sqlStatus, args: []string{"--target-time", at, "--confirm", "main"}, wantCode: exitOK, wantPosted: "bb_old", wantOut: "checked only by the server"},
		{name: "in place after a later restore", status: sqlStatus, args: []string{"--target-time", at, "--confirm", "main"}, restores: later, wantCode: exitValidation, wantOut: "abandoned timeline"},
		{name: "unreadable history is noted", status: sqlStatus, args: []string{"--target-time", at, "--confirm", "main"}, restores: "broken", wantCode: exitOK, wantPosted: "bb_old", wantOut: "could not be read"},
		{name: "dropped connection is unclear", status: sqlStatus, args: []string{"--target-time", at, "--restore-as", "copy", "--yes"}, drop: true, wantCode: exitNetwork, wantPosted: "bb_old", wantOut: "unclear"},
		{name: "no terminal without yes", status: sqlStatus, args: []string{"--target-time", at, "--restore-as", "copy"}, wantCode: exitValidation, wantOut: "--yes"},
		{name: "in place needs the name", status: sqlStatus, args: []string{"--target-time", at, "--yes"}, wantCode: exitValidation, wantOut: "REPLACED"},
		{name: "dry run", status: sqlStatus, args: []string{"--target-time", at, "--dry-run", "--json"}, wantCode: exitOK, wantOut: `"base_backup_id": "bb_old"`},
		{name: "outside window", status: sqlStatus, args: []string{"--target-time", "2026-08-01T00:00:00Z", "--restore-as", "copy", "--yes"}, wantCode: exitValidation, wantOut: "possible window"},
		{name: "no zone", status: sqlStatus, args: []string{"--target-time", "2026-09-02T12:00:00", "--restore-as", "copy", "--yes"}, wantCode: exitValidation, wantOut: "needs a zone"},
		{name: "unreadable window", status: unreadable, args: []string{"--target-time", at, "--restore-as", "copy", "--yes"}, wantCode: exitValidation, wantOut: "container is not running"},
		{name: "mongo needs restore as", status: mongoStatus, args: []string{"--target-time", at}, wantCode: exitValidation, wantOut: "--restore-as"},
		{name: "mongo gap", status: mongoStatus, args: []string{"--target-time", "2026-09-01T12:00:00Z", "--restore-as", "copy", "--yes"}, wantCode: exitValidation, wantOut: "gap"},
		{name: "mongo pick", status: mongoStatus, args: []string{"--target-time", at, "--restore-as", "copy", "--yes"}, wantCode: exitOK, wantPosted: "bk_1"},
		{name: "5xx is unclear", status: sqlStatus, args: []string{"--target-time", at, "--restore-as", "copy", "--yes"}, postStatus: http.StatusBadGateway, wantCode: exitAPIError, wantPosted: "bb_old", wantOut: "unclear"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			posts, posted := 0, ""
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodPost:
					var body map[string]string
					_ = json.NewDecoder(r.Body).Decode(&body)
					posts, posted = posts+1, body["base_backup_id"]
					if tc.drop {
						panic(http.ErrAbortHandler)
					}
					if tc.postStatus != 0 {
						w.WriteHeader(tc.postStatus)
						_, _ = io.WriteString(w, `{"error":"bad gateway"}`)
						return
					}
					w.WriteHeader(http.StatusAccepted)
					_, _ = io.WriteString(w, `{"id":"pitr_1","database_name":"main","status":"running"}`)
				case strings.HasSuffix(r.URL.Path, "/pitr-restores"):
					switch tc.restores {
					case "broken":
						w.WriteHeader(http.StatusInternalServerError)
					case "":
						_, _ = io.WriteString(w, `[]`)
					default:
						_, _ = io.WriteString(w, tc.restores)
					}
				case strings.HasSuffix(r.URL.Path, "/pitr"):
					_, _ = io.WriteString(w, tc.status)
				case strings.HasSuffix(r.URL.Path, "/base-backups"):
					_, _ = io.WriteString(w, bases)
				case strings.HasSuffix(r.URL.Path, "/oplog-capture"):
					_, _ = io.WriteString(w, capture)
				case strings.HasSuffix(r.URL.Path, "/backups"):
					_, _ = io.WriteString(w, dumps)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()

			var stdout, stderr bytes.Buffer
			args := append([]string{"pitr", "restore", "main", "--api-url", srv.URL}, tc.args...)
			code := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
			all := stdout.String() + stderr.String()
			if code != tc.wantCode {
				t.Fatalf("exit = %d, want %d: %s", code, tc.wantCode, all)
			}
			wantPosts := 0
			if tc.wantPosted != "" {
				wantPosts = 1
			}
			if posts != wantPosts || posted != tc.wantPosted {
				t.Errorf("posts = %d with backup %q, want %d with %q", posts, posted, wantPosts, tc.wantPosted)
			}
			if tc.wantOut == "REPLACED-not" {
				if strings.Contains(all, "REPLACED") || !strings.Contains(all, "stays as it is") {
					t.Errorf("restore into a new database describes the wrong effect: %s", all)
				}
			} else if !strings.Contains(all, tc.wantOut) {
				t.Errorf("output lacks %q: %s", tc.wantOut, all)
			}
		})
	}
}
