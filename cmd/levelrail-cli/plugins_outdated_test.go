package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/experimental"
)

func TestRun_PluginsUpdateAllGoesOnAfterAFailure(t *testing.T) {
	experimental.Set(experimental.Plugins)
	restoreAllExperimental(t)
	var started []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var out any
		switch {
		case r.URL.Path == "/api/v1/plugin-marketplace":
			cat := apiclient.MarketplaceCatalog{}
			for _, id := range []string{"broken", "wider", "fine"} {
				cat.Entries = append(cat.Entries, apiclient.MarketplaceEntry{ID: id, SourceID: "default", Version: "2.0.0", InstalledVersion: "1.0.0", UpdateAvailable: true})
			}
			out = cat
		case r.URL.Path == "/api/v1/plugin-marketplace/preview":
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			pv := apiclient.MarketplacePreview{Entry: apiclient.MarketplaceEntry{ID: in["id"], Version: "2.0.0", Abilities: []string{"read"}}, SourceID: "default", KeyTrusted: true, Action: "upgrade", InstalledVersion: "1.0.0"}
			if in["id"] == "wider" {
				pv.AddedHosts = []string{"new.example.com"}
			}
			out = pv
		case r.Method == http.MethodPost:
			var in apiclient.InstallJobInput
			_ = json.NewDecoder(r.Body).Decode(&in)
			started = append(started, in.PluginID)
			w.WriteHeader(http.StatusAccepted)
			out = apiclient.InstallJobStarted{ID: in.PluginID}
		case r.URL.Path == "/api/v1/plugins/fine":
			out = apiclient.Plugin{Name: "fine", Version: "2.0.0"}
		case strings.HasSuffix(r.URL.Path, "/broken"):
			out = apiclient.InstallJob{PluginID: "broken", State: "rolled_back", Error: "handshake refused", Steps: []apiclient.InstallJobStep{{Name: "starting", State: "failed"}}}
		default:
			out = apiclient.InstallJob{PluginID: "fine", State: "ready"}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	code := run("levelrail-cli-test", []string{"plugins", "update", "--all", "--yes", "--api-url", srv.URL, "--token", "t"}, &stdout, &stderr, envMap())
	if code != exitAPIError || !slices.Equal(started, []string{"broken", "fine"}) {
		t.Fatalf("exit %d, started %v, stderr %q", code, started, stderr.String())
	}
	for _, want := range []string{"broken 1.0.0 to 2.0.0: rolled_back", "failed step: starting", "wider 1.0.0 to 2.0.0: needs_review", "--approve-hosts new.example.com", "fine 1.0.0 to 2.0.0: ready"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("output misses %q:\n%s", want, stdout.String())
		}
	}

	// A single update keeps the list of install results scripts already read.
	stdout.Reset()
	code = run("levelrail-cli-test", []string{"plugins", "marketplace", "update", "fine", "--approve-abilities", "read", "--yes", "--json", "--api-url", srv.URL, "--token", "t"}, &stdout, &stderr, envMap())
	var got []apiclient.MarketplaceInstallResult
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil || code != exitOK {
		t.Fatalf("exit %d, err %v, output %q", code, err, stdout.String())
	}
	if len(got) != 1 || got[0].Plugin.Name != "fine" || got[0].Plugin.Version != "2.0.0" || got[0].Action != "upgrade" {
		t.Fatalf("result = %+v", got)
	}
}

func TestRun_PluginsUpdateExitCodesSayWhatIsLeft(t *testing.T) {
	experimental.Set(experimental.Plugins)
	restoreAllExperimental(t)
	wider := apiclient.MarketplaceEntry{ID: "wider", SourceID: "default", Version: "2.0.0", InstalledVersion: "1.0.0", Installed: true, UpdateAvailable: true}
	listed := apiclient.MarketplaceEntry{ID: "listed", SourceID: "default", Version: "2.0.0"}
	current := apiclient.MarketplaceEntry{ID: "current", SourceID: "default", Version: "2.0.0", InstalledVersion: "2.0.0", Installed: true}
	good := apiclient.MarketplaceSource{ID: "default", Name: "Default", Status: "ok"}
	bad := apiclient.MarketplaceSource{ID: "other", Name: "Other", Status: "error", Error: "timeout"}
	cases := []struct {
		name    string
		args    []string
		entries []apiclient.MarketplaceEntry
		sources []apiclient.MarketplaceSource
		code    int
		says    string
	}{
		{"nothing waits", []string{"--all"}, []apiclient.MarketplaceEntry{current}, []apiclient.MarketplaceSource{good}, exitOK, "nothing to update"},
		{"only reviews wait", []string{"--all"}, []apiclient.MarketplaceEntry{wider, current}, []apiclient.MarketplaceSource{good}, exitNotLive, "every waiting update needs your review"},
		{"a source was not read", []string{"--all"}, []apiclient.MarketplaceEntry{wider}, []apiclient.MarketplaceSource{good, bad}, exitCheckFailed, "updates may be missing"},
		{"current by name", []string{"current"}, []apiclient.MarketplaceEntry{current}, []apiclient.MarketplaceSource{good}, exitOK, "nothing to update"},
		{"unknown name", []string{"nope"}, []apiclient.MarketplaceEntry{current}, []apiclient.MarketplaceSource{good}, exitCodeForError(errors.New("x")), "is not listed"},
		{"not installed", []string{"listed"}, []apiclient.MarketplaceEntry{listed}, []apiclient.MarketplaceSource{good}, exitCodeForError(errors.New("x")), "is not installed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.HasSuffix(r.URL.Path, "/preview") {
					_ = json.NewEncoder(w).Encode(apiclient.MarketplacePreview{Entry: wider, SourceID: "default", KeyTrusted: true, Action: "upgrade", AddedHosts: []string{"new.example.com"}})
					return
				}
				_ = json.NewEncoder(w).Encode(apiclient.MarketplaceCatalog{Entries: tc.entries, Sources: tc.sources})
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			args := append([]string{"plugins", "update"}, tc.args...)
			code := run("levelrail-cli-test", append(args, "--yes", "--api-url", srv.URL, "--token", "t"), &stdout, &stderr, envMap())
			if code != tc.code || !strings.Contains(stdout.String()+stderr.String(), tc.says) {
				t.Fatalf("exit %d, want %d\nstdout %q\nstderr %q", code, tc.code, stdout.String(), stderr.String())
			}
		})
	}
	if exitCodeForError(errors.New("x")) == exitOK {
		t.Fatal("a plain error must not exit 0")
	}
}
