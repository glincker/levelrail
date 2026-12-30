package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type timeMachineFake struct {
	at       string
	restores []map[string]any
	refuse   bool
}

func (f *timeMachineFake) serve(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/plan"):
			_, _ = w.Write([]byte(`{"plan":{"changes":[{"kind":"App","name":"web","action":"update"}],"summary":{"update":1},"hash":"h1"},"notes":[{"code":"env_missing","kind":"App","name":"web","detail":"API_KEY"}],"created_since":[{"kind":"App","name":"new"}]}`))
		case strings.HasSuffix(r.URL.Path, "/restore"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.restores = append(f.restores, body)
			if f.refuse {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"the plan is stale","code":"plan_stale"}`))
				return
			}
			_, _ = w.Write([]byte(`{"result":{"results":[{"kind":"App","name":"web","status":"updated"}],"applied":1},"before_snapshot_id":9}`))
		default:
			if at := r.URL.Query().Get("at"); at != "" {
				f.at = at
			}
			_, _ = w.Write([]byte(`{"enabled":true,"items":[{"id":7,"at":"2026-01-05T09:00:00Z"}]}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func runTimeMachineCLI(srv *httptest.Server, args ...string) (int, string) {
	var out, errb bytes.Buffer
	code := run("levelrail-cli-test", append(args, "--api-url", srv.URL, "--token", "t"), &out, &errb, envMap())
	return code, out.String() + errb.String()
}

func TestTimeMachinePointTime(t *testing.T) {
	now := time.Date(2026, 12, 29, 16, 0, 0, 0, time.FixedZone("x", 3600))
	for in, want := range map[string]time.Time{
		"2h":                   now.Add(-2 * time.Hour),
		"3d":                   now.AddDate(0, 0, -3),
		"2026-12-29 14:00":     time.Date(2026, 12, 29, 14, 0, 0, 0, now.Location()),
		"2026-12-29T14:00:00Z": time.Date(2026, 12, 29, 14, 0, 0, 0, time.UTC),
	} {
		if got, err := parsePointTime(in, now); err != nil || !got.Equal(want) {
			t.Errorf("%q = %v, %v, want %v", in, got, err, want)
		}
	}
	if _, err := parsePointTime("yesterday", now); err == nil {
		t.Error("yesterday was accepted")
	}
}

func TestTimeMachineRestore(t *testing.T) {
	f := &timeMachineFake{}
	srv := f.serve(t)
	old := stdinSource
	t.Cleanup(func() { stdinSource = old })
	stdinSource = strings.NewReader("y\n")

	code, out := runTimeMachineCLI(srv, "time-machine", "restore", "--at", "2h")
	if code != exitValidation || len(f.restores) != 0 || !strings.Contains(out, "--yes") || !strings.Contains(out, "picked point 7") || f.at == "" {
		t.Errorf("without a terminal: exit %d, at %q, writes %d, %s", code, f.at, len(f.restores), out)
	}
	if !strings.Contains(out, "API_KEY") || !strings.Contains(out, "App/new") {
		t.Errorf("plan lacks notes or what stays: %s", out)
	}

	code, out = runTimeMachineCLI(srv, "time-machine", "restore", "7", "--only", "App/web", "--yes")
	if code != exitOK || len(f.restores) != 1 || !strings.Contains(out, "time-machine restore 9 --only App/web") {
		t.Fatalf("restore: exit %d, writes %d, %s", code, len(f.restores), out)
	}
	body, _ := json.Marshal(f.restores[0])
	if want := `{"expected_plan_hash":"h1","resources":[{"kind":"App","name":"web"}]}`; string(body) != want {
		t.Errorf("sent %s, want %s", body, want)
	}

	f.refuse = true
	code, out = runTimeMachineCLI(srv, "time-machine", "restore", "7", "--yes")
	if code == exitOK || !strings.Contains(out, "changed between the plan and the restore") {
		t.Errorf("refusal: exit %d, %s", code, out)
	}
}
