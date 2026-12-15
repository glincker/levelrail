package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintUpgradeStatusAhead(t *testing.T) {
	latest, schema := "v0.7.0", 2690
	var out bytes.Buffer
	printUpgradeStatus(&out, updatePreflight{CurrentVersion: "dev", LatestVersion: &latest, State: "ahead_of_releases", StateReason: "newer data", DBSchema: &schema})
	for _, want := range []string{"state:           ahead_of_releases", "reason:          newer data", "2690"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in %q", want, out.String())
		}
	}
}

func TestUpgradeCheckGate(t *testing.T) {
	stale := true
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/updates/preflight", func(w http.ResponseWriter, _ *http.Request) {
		p := map[string]any{"current_version": "1.0.0", "blocked": stale, "checks": []any{}}
		if stale {
			p["blockers"] = []any{map[string]any{"code": "backup_recent", "name": "Recent backup", "message": "newest backup is 3 days old", "command": "levelrail-cli upgrade backup-now"}}
		}
		_ = json.NewEncoder(w).Encode(p)
	})
	mux.HandleFunc("/api/v1/updates/self-upgrade/plan", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"can_apply": true})
	})
	mux.HandleFunc("/api/v1/nodes/version-skew", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"control_plane_version": "1.0.0", "behind": 0})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	var out, errb bytes.Buffer
	code := run("levelrail-cli-test", []string{"upgrade", "check", "--json", "--api-url", srv.URL}, &out, &errb, envMap())
	var rep upgradeReadiness
	if code != exitCheckFailed || json.Unmarshal(out.Bytes(), &rep) != nil || rep.Ready || len(rep.Blockers) != 1 || rep.Blockers[0].Code != "backup_recent" {
		t.Fatalf("blocked: code=%d out=%s", code, out.String())
	}
	stale = false
	out.Reset()
	code = run("levelrail-cli-test", []string{"upgrade", "check", "--json", "--api-url", srv.URL}, &out, &errb, envMap())
	if code != exitOK || !strings.Contains(out.String(), `"ready": true`) && !strings.Contains(out.String(), `"ready":true`) {
		t.Fatalf("clear: code=%d out=%s", code, out.String())
	}
	if rep := buildUpgradeReadiness(updatePreflight{}, nil, &apiclient.NodeVersionSkew{Behind: 1, Nodes: []apiclient.NodeVersionSkewNode{{Name: "n1", NeedsUpdate: true}}}); !rep.Ready || len(rep.Warnings) != 1 || rep.Warnings[0].Code != "agent_version_skew" {
		t.Fatalf("skew: %+v", rep)
	}
}
