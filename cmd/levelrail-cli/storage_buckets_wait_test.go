package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

type fakeBucketLister struct {
	states []string
	calls  int
}

func (f *fakeBucketLister) ListStorageBuckets(context.Context, string) ([]apiclient.StorageBucket, error) {
	i := f.calls
	if i >= len(f.states) {
		i = len(f.states) - 1
	}
	f.calls++
	return []apiclient.StorageBucket{{ID: "sb_1", Name: "media", State: f.states[i], StateReason: "disk full"}}, nil
}

func TestWaitBucketReady(t *testing.T) {
	env := func(k string) (string, bool) {
		switch k {
		case envProvisionPoll:
			return "1ms", true
		case envProvisionTimeout:
			return "50ms", true
		}
		return "", false
	}
	tests := []struct {
		name    string
		states  []string
		wantErr string
		polls   int
	}{
		{"ready immediately", []string{"ready"}, "", 1},
		{"ready after polls", []string{"pending", "pending", "ready"}, "", 3},
		{"failed", []string{"pending", "failed"}, "failed to become ready: disk full", 2},
		{"timeout", []string{"pending"}, "timed out after 50ms waiting for bucket \"media\"", -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeBucketLister{states: tt.states}
			var w bytes.Buffer
			_, err := waitBucketReady(context.Background(), f, apiclient.StorageBucket{ID: "sb_1", Name: "media"}, "lr", &w, false, env)
			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
			if tt.polls > 0 && f.calls != tt.polls {
				t.Fatalf("polls = %d, want %d", f.calls, tt.polls)
			}
		})
	}
}

func TestBucketsCreateWaitModes(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantListed bool
		wantOut    string
	}{
		{"wait by default", nil, true, "created, ready (id"},
		{"no-wait skips", []string{"--no-wait"}, false, "created (id"},
		{"json stays clean", []string{"--json"}, true, `"state": "ready"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			listed := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					w.WriteHeader(http.StatusCreated)
					_, _ = w.Write([]byte(`{"id":"sb_1","name":"media","state":"pending"}`))
					return
				}
				listed = true
				_, _ = w.Write([]byte(`[{"id":"sb_1","name":"media","state":"ready"}]`))
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			env := func(string) (string, bool) { return "", false }
			args := append([]string{"storage", "buckets", "create", "--name", "media", "--api-url", srv.URL, "--token", "t"}, tt.args...)
			if code := run("lr", args, &stdout, &stderr, env); code != exitOK {
				t.Fatalf("exit = %d stderr = %s", code, stderr.String())
			}
			if listed != tt.wantListed {
				t.Fatalf("listed = %v, want %v", listed, tt.wantListed)
			}
			if !strings.Contains(stdout.String(), tt.wantOut) {
				t.Fatalf("stdout = %s", stdout.String())
			}
			if strings.Contains(tt.name, "json") && strings.Contains(stdout.String(), "waiting") {
				t.Fatalf("progress leaked into JSON stdout: %s", stdout.String())
			}
		})
	}
}
