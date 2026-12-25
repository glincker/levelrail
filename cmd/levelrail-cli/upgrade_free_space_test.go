package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

type freeSpaceFake struct {
	cleaned string // body of the real cleanup run
	started bool
	freeOK  bool // whether cleanup makes enough room
}

func (f *freeSpaceFake) server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/updates/self-upgrade/plan":
			_ = json.NewEncoder(w).Encode(apiclient.SelfUpgradePlan{
				CurrentVersion: "v1.0.0", TargetVersion: "v1.1.0", CanApply: true,
				Disk: apiclient.SelfUpgradeDisk{Known: true, OK: f.cleaned != "" && f.freeOK, FreeBytes: 100 << 20, RequiredBytes: 900 << 20},
			})
		case "/api/v1/system/janitor/run":
			if r.URL.Query().Get("dry_run") == "true" {
				_, _ = io.WriteString(w, `{"dry_run":true,"stages":[
					{"stage":"containers","items":[{"name":"old-ctr","action":"would_remove"}]},
					{"stage":"images","items":[{"name":"abc123","action":"would_remove","size_bytes":1048576},{"name":"kept1","action":"kept"}]},
					{"stage":"build_cache","items":[{"name":"up to 3 cache records","action":"would_remove"}]},
					{"stage":"volumes","items":[{"name":"app-web-data","action":"would_remove"}]}]}`)
				return
			}
			body, _ := io.ReadAll(r.Body)
			f.cleaned = string(body)
			_, _ = io.WriteString(w, `{"reclaimed_bytes":1048576,"stages":[]}`)
		case "/api/v1/updates/self-upgrade":
			f.started = true
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"status":"started","target_version":"v1.1.0"}`)
		case "/api/v1/updates/self-upgrade/attempts":
			_, _ = io.WriteString(w, `{"attempts":[]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRun_UpgradeFreeSpace(t *testing.T) {
	apply := func(t *testing.T, f *freeSpaceFake, extra ...string) (int, string) {
		t.Helper()
		var out, errOut bytes.Buffer
		args := append([]string{"upgrade", "--apply", "--no-wait", "--api-url", f.server(t).URL}, extra...)
		code := run("levelrail-cli-test", args, &out, &errOut, envMap())
		return code, out.String() + errOut.String()
	}

	t.Run("short disk names the flag before skip-backup", func(t *testing.T) {
		f := &freeSpaceFake{}
		code, out := apply(t, f)
		_, msg, _ := strings.Cut(out, "not enough free disk")
		i, j := strings.Index(msg, "--free-space"), strings.Index(msg, "--skip-backup")
		if code == exitOK || i < 0 || j < i || f.cleaned != "" || f.started {
			t.Fatalf("code=%d cleaned=%q started=%v out=%s", code, f.cleaned, f.started, out)
		}
	})
	t.Run("without confirmation nothing is removed", func(t *testing.T) {
		f := &freeSpaceFake{freeOK: true}
		code, out := apply(t, f, "--free-space")
		if code == exitOK || !strings.Contains(out, "abc123") || f.cleaned != "" || f.started {
			t.Fatalf("code=%d cleaned=%q started=%v out=%s", code, f.cleaned, f.started, out)
		}
	})
	t.Run("removes only previewed images and cache, then upgrades", func(t *testing.T) {
		f := &freeSpaceFake{freeOK: true}
		code, out := apply(t, f, "--free-space", "--yes")
		want := `{"items":[{"stage":"images","names":["abc123"]},{"stage":"build_cache","names":["up to 3 cache records"]}]}`
		if code != exitOK || strings.TrimSpace(f.cleaned) != want || !f.started {
			t.Fatalf("code=%d cleaned=%q started=%v out=%s", code, f.cleaned, f.started, out)
		}
	})
	t.Run("still short after cleanup does not upgrade", func(t *testing.T) {
		f := &freeSpaceFake{}
		code, out := apply(t, f, "--free-space", "--yes")
		if code == exitOK || !strings.Contains(out, "still not enough") || f.started {
			t.Fatalf("code=%d started=%v out=%s", code, f.started, out)
		}
	})
}
