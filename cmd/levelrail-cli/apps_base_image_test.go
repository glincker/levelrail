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

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintBaseImageHuman(t *testing.T) {
	at := time.Now()
	var out bytes.Buffer
	printBaseImageHuman(&out, "lr", "web", apiclient.BaseImageStatus{
		CheckEnabled: true, Recorded: true, UpdateAvailable: true,
		Images:  []apiclient.BaseImage{{Ref: "alpine:3.20", Updated: true, CheckedAt: &at}},
		Rebuild: apiclient.BaseImageRebuild{Available: true},
	})
	got := out.String()
	for _, want := range []string{"base image updated", "lr apps base-image rebuild web"} {
		if !strings.Contains(got, want) {
			t.Errorf("output %q lacks %q", got, want)
		}
	}
	if strings.Contains(got, "security fix") {
		t.Errorf("claimed a security fix without scan data: %q", got)
	}
}

func TestRun_AppsBaseImageAutoRebuild(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.URL.Path + " " + strings.TrimSpace(string(body))
		_ = json.NewEncoder(w).Encode(apiclient.BaseImageAutoRebuild{
			Enabled: true, Blocked: "frozen", BlockedMessage: "waiting for the deploy freeze to end",
			LastRun: &apiclient.BaseImageAutoRun{Status: "rolled_back", DeployID: "d2", RollbackDeployID: "d1"},
		})
	}))
	t.Cleanup(srv.Close)
	const path = " /api/v1/apps/web/base-image/auto-rebuild "
	for _, tc := range []struct {
		args []string
		want string
		code int
	}{
		{[]string{"status", "web"}, "GET" + path, exitOK},
		{[]string{"enable", "web"}, "PUT" + path + `{"enabled":true}`, exitOK},
		{[]string{"enable", "web", "--window-cron", "0 3 * * *", "--window-minutes", "60"}, "PUT" + path + `{"enabled":true,"window_cron":"0 3 * * *","window_minutes":60}`, exitOK},
		{[]string{"enable", "web", "--clear-window"}, "PUT" + path + `{"enabled":true,"window_cron":"","window_minutes":0}`, exitOK},
		{[]string{"disable", "web"}, "PUT" + path + `{"enabled":false}`, exitOK},
		{[]string{"enable", "web", "--window-cron", "0 3 * * *"}, "", exitValidation},
	} {
		got = ""
		var stdout, stderr bytes.Buffer
		args := append([]string{"apps", "base-image", "auto-rebuild"}, tc.args...)
		code := run("lr", append(args, "--token", "t", "--api-url", srv.URL), &stdout, &stderr, envMap())
		if code != tc.code || got != tc.want {
			t.Fatalf("%v: exit %d, sent %q, want %q (stderr %q)", tc.args, code, got, tc.want, stderr.String())
		}
		if code == exitOK && (!strings.Contains(stdout.String(), "deploy freeze") || !strings.Contains(stdout.String(), "restored deploy d1")) {
			t.Errorf("%v: stdout = %q", tc.args, stdout.String())
		}
	}
}
