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

// renameMonitorServer adds the monitor routes to the rename control plane.
type renameMonitorServer struct {
	*renameServer
	monitors []apiclient.Monitor
	patches  map[string]apiclient.MonitorPatch
	refuse   bool
}

func (s *renameMonitorServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch id, patch := strings.CutPrefix(r.URL.Path, "/api/v1/monitors/"); {
	case r.URL.Path == "/api/v1/monitors":
		_ = json.NewEncoder(w).Encode(s.monitors)
	case patch && r.Method == http.MethodPatch:
		if s.refuse {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"send the headers again"}`))
			return
		}
		var p apiclient.MonitorPatch
		_ = json.NewDecoder(r.Body).Decode(&p)
		s.patches[id] = p
		_ = json.NewEncoder(w).Encode(apiclient.Monitor{ID: id})
	default:
		s.renameServer.ServeHTTP(w, r)
	}
}

func newRenameMonitorServer() *renameMonitorServer {
	return &renameMonitorServer{
		renameServer: newRenameServer(map[string]string{}),
		patches:      map[string]apiclient.MonitorPatch{},
		monitors: []apiclient.Monitor{
			{ID: "m1", Name: renameOld, Kind: "http", URL: renameOldURL + ":8443/health?full=1"},
			{ID: "m2", Name: "port", Kind: "tcp", Host: renameOld, Port: 443},
			{ID: "m3", Name: "redirect", Kind: "http", URL: renameOldURL, Expect: []apiclient.MonitorRange{{Min: 308, Max: 308}}},
			{ID: "m4", Name: "other", Kind: "http", URL: "https://other.example.com"},
		},
	}
}

func runRenameMonitors(t *testing.T, s *renameMonitorServer, flags ...string) (int, renameResult) {
	t.Helper()
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	t.Setenv(envRetryMax, "0")
	renameTransport = s.renameServer
	t.Cleanup(func() { renameTransport = nil })
	args := append([]string{"domains", "rename", "web", renameOld, renameNew, "--yes", "--json", "--poll", "1ms", "--timeout", "300ms", "--api-url", srv.URL}, flags...)
	var out, errOut bytes.Buffer
	code := run("levelrail-cli-test", args, &out, &errOut, envMap())
	var res renameResult
	if out.Len() > 0 {
		_ = json.Unmarshal(out.Bytes(), &res)
	}
	return code, res
}

func TestDomainsRename_RepointsMonitors(t *testing.T) {
	s := newRenameMonitorServer()
	code, res := runRenameMonitors(t, s)
	if code != exitOK || len(res.Monitors) != 2 || res.Monitors[0].Status != renameMonitorMoved {
		t.Fatalf("code %d monitors %+v", code, res.Monitors)
	}
	if p := s.patches["m1"]; p.URL == nil || *p.URL != renameNewURL+":8443/health?full=1" || p.Name == nil || *p.Name != renameNew {
		t.Errorf("m1 patch %+v", p)
	}
	if p := s.patches["m2"]; p.Host == nil || *p.Host != renameNew || p.Name != nil {
		t.Errorf("m2 patch %+v", p)
	}
	if len(s.patches) != 2 {
		t.Errorf("patched %d monitors", len(s.patches))
	}
}

func TestDomainsRename_MonitorsUntouched(t *testing.T) {
	for name, tc := range map[string]struct {
		flags  []string
		broken bool
		listed int
	}{
		"dry run": {flags: []string{"--dry-run"}, listed: 2},
		"keep":    {flags: []string{"--keep-monitors"}},
		"failed":  {broken: true},
	} {
		t.Run(name, func(t *testing.T) {
			s := newRenameMonitorServer()
			s.noDNS = tc.broken
			code, res := runRenameMonitors(t, s, tc.flags...)
			if (code != exitOK) != tc.broken || len(res.Monitors) != tc.listed || len(s.patches) != 0 {
				t.Errorf("code %d monitors %+v patches %d", code, res.Monitors, len(s.patches))
			}
		})
	}
}

func TestDomainsRename_MonitorUpdateFails(t *testing.T) {
	s := newRenameMonitorServer()
	s.refuse = true
	code, res := runRenameMonitors(t, s)
	if code != exitCheckFailed || res.Status != renameStatusRenamed || s.redirects[renameOld] != renameNewURL {
		t.Fatalf("code %d status %q redirect %q", code, res.Status, s.redirects[renameOld])
	}
	if len(res.Monitors) != 2 || res.Monitors[0].Status != renameMonitorFailed || !strings.Contains(res.Monitors[0].Command, "monitors update m1 --url") {
		t.Errorf("monitors %+v", res.Monitors)
	}
}
