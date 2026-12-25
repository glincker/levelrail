package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_BackupsReadiness(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/backups/coverage" {
			_, _ = io.WriteString(w, `{"targets":[{"id":"bkt_1"}],"resources":[{"kind":"database","name":"orders","target_id":"bkt_1","last_backup_id":"bak_9"}]}`)
			return
		}
		if r.URL.Path != "/api/v1/backups/readiness" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"verdict":"at_risk","summary":{"total":1,"at_risk":1,"without_loss_window":1},"resources":[
			{"kind":"database","name":"orders","verdict":"at_risk","off_box":"none","reasons":[{"code":"no_off_box","text":"no backup is stored away from this server"}]}]}`)
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	if got := run("levelrail-cli-test", []string{"backups", "readiness", "--api-url", srv.URL}, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("exit = %d (stderr=%q)", got, stderr.String())
	}
	for _, want := range []string{"recovery readiness: at risk", "orders", "unknown", "no backup is stored away", "levelrail-cli-test backup-targets create -h"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout.String())
		}
	}
	if got := run("levelrail-cli-test", []string{"backups", "readiness", "--check", "--api-url", srv.URL}, &stdout, &stderr, envMap()); got != exitCheckFailed {
		t.Fatalf("--check exit = %d", got)
	}
}

func TestReadinessNext(t *testing.T) {
	cov := apiclient.BackupCoverageResponse{
		Resources: []apiclient.CoverageRowResource{{Kind: "database", Name: "orders", TargetID: "bkt_1", LastBackupID: "bak_9"}},
		Defaults:  apiclient.BackupDefaults{Schedule: "0 3 * * *", Retain: 7},
	}
	cov.Targets = append(cov.Targets, struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Provider string `json:"provider"`
	}{ID: "bkt_1"})
	for code, want := range map[string]string{
		"no_schedule":     `p backups schedule set orders --target bkt_1 --cron "0 3 * * *" --retain 7`,
		"backup_stale":    "p backups trigger orders --target bkt_1",
		"never_verified":  "p backups drill run --backup bak_9",
		"no_off_box":      "p backup-targets create -h",
		"key_unconfirmed": "",
	} {
		row := apiclient.ReadinessRow{Kind: "database", Name: "orders", Reasons: []apiclient.ReadinessReason{{Code: code}}}
		if got := readinessNext("p", row, cov); got != want {
			t.Errorf("%s: next = %q, want %q", code, got, want)
		}
		row.Name = "unlisted"
		if got := readinessNext("p", row, cov); got != "" {
			t.Errorf("%s: a resource coverage does not list got %q", code, got)
		}
	}
}

func TestReadinessNext_OtherTarget(t *testing.T) {
	cov := apiclient.BackupCoverageResponse{
		Resources: []apiclient.CoverageRowResource{{Kind: "database", Name: "orders", TargetID: "bkt_1", Schedule: "0 3 * * *", LastBackupID: "bak_9"}},
	}
	for _, id := range []string{"bkt_1", "bkt_2"} {
		cov.Targets = append(cov.Targets, struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Provider string `json:"provider"`
		}{ID: id})
	}
	for _, tc := range []struct {
		codes []string
		want  string
	}{
		{[]string{"no_off_box"}, "p backups destinations copy set bkt_2"},
		{[]string{"off_box_unknown"}, "p backups destinations copy set bkt_2"},
		{[]string{"drill_unsupported"}, "p backups trigger orders --target bkt_2"},
		// The schedule lost its target: a full set would reset its saved cron and retention.
		{[]string{"no_schedule"}, "p backups schedule set orders -h"},
		{[]string{"no_off_box", "drill_failed"}, "p backups drill run --backup bak_9"},
	} {
		row := apiclient.ReadinessRow{Kind: "database", Name: "orders"}
		for _, code := range tc.codes {
			row.Reasons = append(row.Reasons, apiclient.ReadinessReason{Code: code})
		}
		if got := readinessNext("p", row, cov); got != tc.want {
			t.Errorf("%v: next = %q, want %q", tc.codes, got, tc.want)
		}
	}
}
