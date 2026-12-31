package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestUpWaitsForHealthyDeploy(t *testing.T) {
	tests := []struct {
		name        string
		outcome     string
		extra       []string
		wantCode    int
		wantErr     string
		wantPolled  bool
		wantURLOnOK bool
	}{
		{"healthy", "", nil, exitOK, "deploy b1: healthy", true, true},
		{"failed shows reason", "failed", nil, exitDeployNotHealthy, "reason: build exploded", true, false},
		{"still running at timeout", "in_progress", []string{"--timeout", "1ms"}, exitDeployTimeout, "deploy b1: timeout", true, false},
		{"no-wait returns at once", "failed", []string{"--no-wait"}, exitOK, "follow it with", false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, srv := newFakeUp(t)
			f.outcome = tc.outcome
			dir := newUpProject(t)
			code, out, errOut := runUpCLI(t, srv, dir, append([]string{"--allow-unpushed"}, tc.extra...)...)
			if code != tc.wantCode {
				t.Fatalf("code = %d, want %d\nstderr: %s", code, tc.wantCode, errOut)
			}
			if !strings.Contains(errOut, tc.wantErr) {
				t.Fatalf("stderr lacks %q:\n%s", tc.wantErr, errOut)
			}
			if polled := f.calls["GET /api/v1/apps/shop/deploys/b1"] > 0; polled != tc.wantPolled {
				t.Fatalf("polled deploy = %v, want %v", polled, tc.wantPolled)
			}
			if has := strings.Contains(out, "https://shop"); has != tc.wantURLOnOK {
				t.Fatalf("stdout URL = %v, want %v (%q)", has, tc.wantURLOnOK, out)
			}
		})
	}
}

func TestUpFirstRunShowsStackAndEndsWithURL(t *testing.T) {
	_, srv := newFakeUp(t)
	code, out, errOut := runUpCLI(t, srv, newUpProject(t), "--allow-unpushed")
	if code != exitOK {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if out != "https://shop.1-2-3-4.sslip.io\n" {
		t.Errorf("stdout = %q, want only the URL", out)
	}
	for _, want := range []string{"framework       Node.js", "port            3000", "railpack (no Dockerfile needed)", "build output (deploy b1)"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut)
		}
	}
	if !strings.HasSuffix(errOut, "\"shop\" is live at:\n") {
		t.Errorf("the URL is not introduced last:\n%s", errOut)
	}
}

// A healthy deploy whose certificate is still pending is held until it is issued.
func TestWaitUpDeployWaitsForPendingCert(t *testing.T) {
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/cert/status"):
			state := certIssued
			if reads.Add(1) == 1 {
				state = certPending
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"state": state})
		case strings.HasSuffix(r.URL.Path, "/deploys/dep_1"):
			_, _ = w.Write([]byte(`{"id":"dep_1","outcome":"healthy"}`))
		case r.URL.Path == "/api/v1/apps/web":
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "web", "domains": []string{"web.test"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	client := apiClientFromFlags("levelrail-cli-test", srv.URL, "t", "", envMap())
	result := upResult{App: "web", DeployID: "dep_1"}
	var stderr bytes.Buffer
	if err := waitUpDeploy(context.Background(), client, &result, time.Minute, &stderr, true); err != nil {
		t.Fatal(err)
	}
	if result.Certificate != certIssued || stderr.Len() != 0 {
		t.Errorf("certificate = %q, stderr = %q; want issued and silent in JSON mode", result.Certificate, stderr.String())
	}
}
