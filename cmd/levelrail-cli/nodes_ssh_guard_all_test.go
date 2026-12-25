package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

type guardFake struct {
	state  map[string]*apiclient.SSHGuard
	fail   map[string]int  // "METHOD id" to status
	drop   map[string]bool // "METHOD id": apply, then close without an answer
	writes []string
	// noLocal lists no node row for the control plane host.
	noLocal bool
}

func newGuardFake(t *testing.T) (*guardFake, string) {
	t.Helper()
	f := &guardFake{fail: map[string]int{}, drop: map[string]bool{}, state: map[string]*apiclient.SSHGuard{
		"a": {Supported: true},
		"b": {Supported: true, Enabled: true},
		"c": {Reason: "SSH guard needs Linux"},
		"e": {Supported: true},
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/nodes" {
			writeJSONResp(w, http.StatusOK, []apiclient.NodeResource{
				{ID: "a", Name: "alpha", Status: "online", IsLocal: !f.noLocal}, {ID: "b", Name: "bravo", Status: "online"},
				{ID: "c", Name: "charlie", Status: "online"}, {ID: "d", Name: "delta", Status: "offline"},
				{ID: "e", Name: "echo", Status: "online"},
			})
			return
		}
		id, sub, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/api/v1/nodes/"), "/")
		g := f.state[id]
		if g == nil {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet {
			f.writes = append(f.writes, r.Method+" "+id)
			if code := f.fail[r.Method+" "+id]; code != 0 {
				writeJSONResp(w, code, map[string]string{"error": "refused"})
				return
			}
			if strings.HasSuffix(sub, "allow") {
				var body map[string]string
				_ = json.NewDecoder(r.Body).Decode(&body)
				g.Allowlist = append(g.Allowlist, body["cidr"])
			} else {
				g.Enabled = true
			}
			if f.drop[r.Method+" "+id] {
				panic(http.ErrAbortHandler)
			}
		}
		writeJSONResp(w, http.StatusOK, g)
	}))
	t.Cleanup(srv.Close)
	return f, srv.URL
}

func TestRun_NodesSSHGuardEveryNode(t *testing.T) {
	for name, tc := range map[string]struct {
		args    []string
		fail    map[string]int
		drop    string
		noLocal bool
		code    int
		writes  []string
		states  map[string]string
	}{
		"allow then on, skips the rest": {
			args:   []string{"on", "--allow", "203.0.113.7", "--yes"},
			code:   exitCheckFailed,
			writes: []string{"POST a", "PUT a", "POST e", "PUT e"},
			states: map[string]string{"a": guardTurnedOn, "b": guardOn, "c": guardUnsupported, "d": guardNotChecked, "e": guardTurnedOn},
		},
		"dry run changes nothing": {
			args:   []string{"on", "--dry-run"},
			states: map[string]string{"a": guardWouldTurnOn, "e": guardWouldTurnOn},
		},
		"status with an offline server succeeds": {
			args:   []string{"status"},
			states: map[string]string{"c": guardUnsupported, "d": guardNotChecked},
		},
		"missing local row is added": {
			args: []string{"on", "--yes"}, noLocal: true, code: exitCheckFailed,
			writes: []string{"PUT local", "PUT a", "PUT e"},
			states: map[string]string{"local": guardTurnedOn},
		},
		"dropped answer confirmed by the read-back": {
			args: []string{"on", "--yes"}, drop: "PUT a", code: exitCheckFailed,
			writes: []string{"PUT a", "PUT e"},
			states: map[string]string{"a": guardTurnedOn, "e": guardTurnedOn},
		},
		"allow succeeds then on fails": {
			args: []string{"on", "--allow", "203.0.113.7", "--yes"}, fail: map[string]int{"PUT a": http.StatusInternalServerError}, code: exitAPIError,
			writes: []string{"POST a", "PUT a"},
			states: map[string]string{"a": guardUnclear, "e": guardNotAttempted},
		},
		"403 stops": {
			args: []string{"on", "--yes"}, fail: map[string]int{"PUT a": http.StatusForbidden}, code: exitAPIError,
			writes: []string{"PUT a"},
			states: map[string]string{"a": guardFailed, "e": guardNotAttempted},
		},
		"allow refused on one server leaves its guard off": {
			args: []string{"on", "--allow", "203.0.113.7", "--yes"}, fail: map[string]int{"POST a": http.StatusConflict}, code: exitAPIError,
			writes: []string{"POST a", "POST e", "PUT e"},
			states: map[string]string{"a": guardFailed, "e": guardTurnedOn},
		},
		"5xx is read back, not repeated": {
			args: []string{"on", "--yes"}, fail: map[string]int{"PUT a": http.StatusInternalServerError}, code: exitAPIError,
			writes: []string{"PUT a"},
			states: map[string]string{"a": guardUnclear, "e": guardNotAttempted},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, url := newGuardFake(t)
			if tc.fail != nil {
				f.fail = tc.fail
			}
			f.drop[tc.drop], f.noLocal = true, tc.noLocal
			if tc.noLocal {
				f.state["local"] = &apiclient.SSHGuard{Supported: true}
			}
			args := append([]string{"nodes", "ssh-guard", "--every-node"}, tc.args...)
			args = append(args, "--json", "--api-url", url)
			var stdout, stderr strings.Builder
			if code := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); code != tc.code {
				t.Fatalf("exit = %d, want %d: %s", code, tc.code, stderr.String())
			}
			if !slices.Equal(f.writes, tc.writes) {
				t.Errorf("writes = %v, want %v", f.writes, tc.writes)
			}
			var report sshGuardEveryReport
			if err := json.Unmarshal([]byte(stdout.String()), &report); err != nil {
				t.Fatalf("stdout is not one JSON document: %v: %s", err, stdout.String())
			}
			if slices.Contains(tc.args, "--dry-run") && !strings.Contains(stderr.String(), "Never blocked") {
				t.Errorf("dry run printed no plan: %s", stderr.String())
			}
			for _, s := range report.Servers {
				if s.ID == "b" && slices.Contains(tc.args, "--allow") && !strings.Contains(s.Reason, "--allow not added") {
					t.Errorf("already guarded server reason = %q", s.Reason)
				}
				if want, ok := tc.states[s.ID]; ok && s.State != want {
					t.Errorf("%s state = %s, want %s (%s)", s.ID, s.State, want, s.Reason)
				}
			}
		})
	}
}

func TestRun_NodesSSHGuardEveryNodeRefusals(t *testing.T) {
	for name, args := range map[string][]string{
		"wide v4":      {"on", "--allow", "0.0.0.0/0", "--yes"},
		"wide v6":      {"on", "--allow", "::/0", "--yes"},
		"no bulk off":  {"off", "--yes"},
		"needs --yes":  {"on"},
		"server named": {"a", "on"},
	} {
		t.Run(name, func(t *testing.T) {
			f, url := newGuardFake(t)
			full := append([]string{"nodes", "ssh-guard", "--every-node"}, args...)
			full = append(full, "--api-url", url)
			var stdout, stderr strings.Builder
			if code := run("levelrail-cli-test", full, &stdout, &stderr, envMap()); code != exitValidation {
				t.Errorf("exit = %d, want %d: %s", code, exitValidation, stderr.String())
			}
			if len(f.writes) != 0 {
				t.Errorf("writes = %v, want none", f.writes)
			}
		})
	}
}

func TestParseGuardAllow(t *testing.T) {
	for in, want := range map[string]string{
		"203.0.113.7":            "203.0.113.7/32",
		"10.0.0.0/8":             "10.0.0.0/8",
		"2001:db8::/16":          "2001::/16",
		"::ffff:203.0.113.0/120": "203.0.113.0/24",
		"0.0.0.0/1":              "",
		"128.0.0.0/7":            "",
		"2000::/15":              "",
		"::ffff:203.0.113.0/95":  "",
		"::ffff:203.0.113.0/100": "",
	} {
		got, err := parseGuardAllow(in)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("parseGuardAllow(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
}

func TestRun_NodesSSHGuardSingleFormUnchanged(t *testing.T) {
	for name, tc := range map[string]struct {
		args   []string
		code   int
		writes []string
	}{
		"on writes once without asking": {args: []string{"a", "on"}, writes: []string{"PUT a"}},
		"generic dry run":               {args: []string{"a", "on", "--dry-run"}},
		"no --yes flag":                 {args: []string{"a", "on", "--yes"}, code: exitUsage},
	} {
		t.Run(name, func(t *testing.T) {
			f, url := newGuardFake(t)
			args := append([]string{"nodes", "ssh-guard"}, tc.args...)
			args = append(args, "--api-url", url)
			var stdout, stderr strings.Builder
			if code := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); code != tc.code {
				t.Errorf("exit = %d, want %d: %s", code, tc.code, stderr.String())
			}
			if !slices.Equal(f.writes, tc.writes) {
				t.Errorf("writes = %v, want %v", f.writes, tc.writes)
			}
		})
	}
}
