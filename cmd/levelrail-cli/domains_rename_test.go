package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/cutoververify"
)

const (
	renameOld = "old.example.com"
	renameNew = "new.example.com"
)

// renameServer is a control plane holding one app, "web", and the sites its names lead to.
type renameServer struct {
	mu        sync.Mutex
	domains   []string
	env       map[string]string
	applied   map[string]string
	version   int
	redirects map[string]string
	// answer is what a name serves on HTTPS: a status and where a redirect leads.
	answer func(domain string) (int, string)
	// settings maps "<domain>/<setting>" to its JSON body.
	settings   map[string]string
	appGate    bool
	proxied    bool
	noDNS      bool
	unhealthy  bool
	noSnapshot bool
	unreadable bool
	// extra is a change somebody else saved; onSave runs after each save.
	extra  []apiclient.PendingChange
	onSave func()
	// refuse answers a request with a status and does nothing; lost does it and answers 502.
	refuse map[string]int
	lost   map[string]bool
	// verifyFails holds the statuses the next checks of a name answer with.
	verifyFails map[string][]int
	writes      []string
}

func newRenameServer(env map[string]string) *renameServer {
	return &renameServer{
		domains: []string{renameOld}, env: env, applied: maps.Clone(env), redirects: map[string]string{},
		answer:   func(string) (int, string) { return http.StatusOK, "" },
		settings: map[string]string{}, refuse: map[string]int{}, lost: map[string]bool{}, verifyFails: map[string][]int{},
	}
}

// RoundTrip answers the CLI's own request to a site.
func (s *renameServer) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unreadable {
		return nil, errors.New("no route to host")
	}
	status, location := s.answer(r.URL.Hostname())
	return &http.Response{StatusCode: status, Header: http.Header{"Location": {location}}, Body: http.NoBody, Request: r}, nil
}

func (s *renameServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	call := r.Method + " " + path
	fail := func(code int) {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	}
	if r.Method != http.MethodGet {
		s.writes = append(s.writes, call)
	}
	if code := s.refuse[call]; code != 0 {
		fail(code)
		return
	}
	lose := s.lost[call]
	reply := func(v any) {
		if lose {
			fail(http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(v)
	}
	switch {
	case path == "apps/web":
		reply(apiclient.AppResource{Name: "web", Domains: s.domains, Env: s.env, EnvVersion: s.version})
	case path == "apps/web/environment-domains":
		reply(apiclient.AppEnvironmentDomains{App: "web", DefaultDomains: s.domains})
	case path == "apps/web/login-gate":
		reply(apiclient.AppLoginGateResource{App: "web", Enabled: s.appGate, Domains: s.domains})
	case path == "apps/web/pending-changes":
		reply(s.pending())
	case path == "apps/web/domains" && r.Method == http.MethodPatch:
		var req apiclient.EditDomainsRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		s.domains = append(s.domains, req.Add...)
		reply(apiclient.EditDomainsResult{App: "web", Domains: s.domains, Changed: true})
	case path == "apps/web/env/apply":
		var req apiclient.EnvApplyRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.ExpectedVersion == nil || *req.ExpectedVersion != s.version {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"the env changed","code":"` + apiclient.EnvConflictCode + `"}`))
			return
		}
		maps.Copy(s.env, req.Set)
		s.version++
		if s.onSave != nil {
			s.onSave()
		}
		reply(apiclient.EnvApplyResult{App: "web", Changed: true, EnvVersion: s.version})
	case path == "apps/web/apply-pending":
		if !s.unhealthy {
			s.applied = maps.Clone(s.env)
		}
		reply(apiclient.ApplyPendingResult{})
	case path == "apps/web/restart":
		reply(apiclient.AppResource{Name: "web"})
	case path == "domains/reach":
		body := s.settings[r.URL.Query().Get("domain")+"/reach"]
		if body == "" {
			body = `{"mode":"direct"}`
		}
		reply(json.RawMessage(body))
	case strings.HasPrefix(path, "domains/") && strings.HasSuffix(path, "/verify"):
		domain := strings.Split(path, "/")[1]
		if codes := s.verifyFails[domain]; len(codes) > 0 {
			s.verifyFails[domain] = codes[1:]
			fail(codes[0])
			return
		}
		reply(s.verify(domain))
	case strings.HasPrefix(path, "apps/web/domains/"):
		domain, what, _ := strings.Cut(strings.TrimPrefix(path, "apps/web/domains/"), "/")
		if what == "redirect" {
			if r.Method == http.MethodPut {
				var req apiclient.SetDomainRedirectRequest
				_ = json.NewDecoder(r.Body).Decode(&req)
				s.redirects[domain] = req.TargetURL
			}
			reply(apiclient.DomainRedirectResource{Domain: domain, Enabled: s.redirects[domain] != "", TargetURL: s.redirects[domain]})
			return
		}
		body := s.settings[domain+"/"+what]
		if body == "" {
			body = `{}`
		}
		reply(json.RawMessage(body))
	default:
		http.NotFound(w, r)
	}
}

func (s *renameServer) pending() apiclient.PendingChanges {
	var keys []string
	for k, v := range s.env {
		if s.applied[k] != v {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	changes := slices.Clone(s.extra)
	if len(keys) > 0 {
		if s.noSnapshot {
			keys = nil
		}
		changes = append(changes, apiclient.PendingChange{Kind: "env", Keys: keys})
	}
	return apiclient.PendingChanges{Pending: len(changes) > 0, Changes: changes}
}

func (s *renameServer) verify(domain string) apiclient.DomainVerifyReport {
	status, _ := s.answer(domain)
	dns, rest, detail := cutoververify.Pass, cutoververify.Pass, fmt.Sprintf("status %d, first byte in 5 ms", status)
	if status >= http.StatusInternalServerError {
		rest = cutoververify.Fail
	}
	if s.proxied {
		dns = cutoververify.Warn
	}
	if domain == renameNew && s.noDNS {
		dns, rest, detail = cutoververify.Fail, cutoververify.Warn, "not checked: DNS does not point at this server yet"
	}
	return apiclient.DomainVerifyReport{Domain: domain, Summary: domain + " checked", Lines: []cutoververify.Line{
		{ID: cutoververify.LineDNS, Verdict: dns, Detail: "resolved"},
		{ID: cutoververify.LineCertificate, Verdict: cutoververify.Pass, Detail: detail},
		{ID: cutoververify.LineResponse, Verdict: rest, Detail: detail},
	}}
}

func runRenameSplit(t *testing.T, s *renameServer, flags ...string) (code int, stdout, stderr string) {
	t.Helper()
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	// Without this the client itself waits seconds after a busy answer.
	t.Setenv(envRetryMax, "0")
	renameTransport = s
	t.Cleanup(func() { renameTransport = nil })
	args := append([]string{"domains", "rename", "web", renameOld, renameNew, "--yes", "--poll", "1ms", "--timeout", "300ms", "--api-url", srv.URL}, flags...)
	var out, errOut bytes.Buffer
	code = run("levelrail-cli-test", args, &out, &errOut, envMap())
	return code, out.String(), errOut.String()
}

func runRename(t *testing.T, s *renameServer, flags ...string) (int, string) {
	t.Helper()
	code, stdout, stderr := runRenameSplit(t, s, flags...)
	return code, stdout + stderr
}

// renameAnswers gives each name a fixed answer, written as "<status> <location>".
func renameAnswers(old, next string) func(string) (int, string) {
	return func(domain string) (int, string) {
		text := next
		if domain == renameOld {
			text = old
		}
		var status int
		var location string
		_, _ = fmt.Sscan(text, &status, &location)
		return status, location
	}
}

const (
	renameOldURL = "https://" + renameOld
	renameNewURL = "https://" + renameNew
	renameAdd    = "PATCH apps/web/domains"
	renameSave   = "POST apps/web/env/apply"
	renameApply  = "POST apps/web/apply-pending"
	renameBoot   = "POST apps/web/restart"
)

func TestDomainsRename_Clean(t *testing.T) {
	s := newRenameServer(map[string]string{"APP_URL": renameOldURL + ":8443/base", "TOKEN": apiclient.MaskedEnvValue})
	code, out := runRename(t, s)
	if code != exitOK {
		t.Fatalf("code %d: %s", code, out)
	}
	if got := s.applied["APP_URL"]; got != renameNewURL+":8443/base" {
		t.Errorf("APP_URL = %q", got)
	}
	if s.env["TOKEN"] != apiclient.MaskedEnvValue || s.redirects[renameOld] != renameNewURL {
		t.Errorf("token %q redirect %q", s.env["TOKEN"], s.redirects[renameOld])
	}
	if !strings.Contains(out, "not checked (masked or secret): TOKEN") || strings.Contains(out, "8443") {
		t.Errorf("plan must name masked keys and print no values: %s", out)
	}

	writes := len(s.writes)
	if code, out = runRename(t, s); code != exitOK || len(s.writes) != writes || !strings.Contains(out, "nothing to do") {
		t.Errorf("second run: code %d writes %v: %s", code, s.writes, out)
	}
}

// Each case has no variable to move, so only the answers of the two names decide.
func TestDomainsRename_Answers(t *testing.T) {
	const access = "https://team.example.net/login"
	cases := []struct {
		name      string
		old, next string
		attached  bool
		setup     func(*renameServer)
		flags     []string
		want      string // empty means the rename goes through
		added     bool   // new was added before the stop
	}{
		{name: "same login page", old: "302 /login", next: "302 /login"},
		{name: "old already leads to new", old: "301 " + renameNewURL + "/", next: "200"},
		{name: "loop back to old", old: "302 /login", next: "301 " + renameOldURL + "/", want: "would loop", added: true},
		{name: "new redirects elsewhere", old: "200", next: "302 " + access, want: "answers status 302 to team.example.net", added: true},
		{name: "new redirects to another page", old: "302 /login", next: "302 /setup", want: "to its own /setup", added: true},
		{name: "new is open where old asks to log in", old: "302 /login", next: "200", want: "answers status 200", added: true},
		{name: "new answers 404", old: "200", next: "404", want: "answers status 404", added: true},
		{name: "new asks for a password", old: "200", next: "401", want: "answers status 401", added: true},
		{name: "old answers 401", old: "401", next: "200", want: "something may protect it"},
		{name: "old answers 403", old: "403", next: "200", want: "something may protect it"},
		{name: "old behind an access proxy", old: "302 " + access, next: "200", want: "something may protect it"},
		{name: "attached new is open", old: "403", next: "200", attached: true, want: "protection is not proven"},
		{name: "attached new answers 404 not 401", old: "401", next: "404", attached: true, want: "protection is not proven"},
		{name: "attached new has the same proxy", old: "302 " + access, next: "302 " + access, attached: true},
		{name: "attached new answers the same 401", old: "401", next: "401", attached: true},
		{name: "redirect cannot be read", old: "302 /login", next: "302 /login", setup: func(s *renameServer) { s.unreadable = true }, want: "could not be read from here"},
		{name: "old is broken", old: "500", next: "200", want: "has to be known first"},
		{name: "new is broken", old: "200", next: "503", want: "not serving over HTTPS yet", added: true},
		{name: "DNS never arrives", old: "200", next: "200", setup: func(s *renameServer) { s.noDNS = true }, want: "not serving over HTTPS yet", added: true},
		{name: "check busy, then fine", old: "200", next: "200", setup: func(s *renameServer) {
			s.verifyFails[renameOld] = []int{http.StatusTooManyRequests, http.StatusBadGateway}
			s.verifyFails[renameNew] = []int{http.StatusTooManyRequests, http.StatusInternalServerError}
		}},
		{name: "check of old stays busy", old: "302 /", next: "301 " + renameOldURL, setup: func(s *renameServer) {
			s.verifyFails[renameOld] = slices.Repeat([]int{http.StatusTooManyRequests}, 10000)
		}, want: "has to be known first"},
		{name: "proxied", old: "200", next: "200", setup: func(s *renameServer) { s.proxied = true }, want: "add --allow-proxied", added: true},
		{name: "proxied and allowed", old: "200", next: "200", setup: func(s *renameServer) { s.proxied = true }, flags: []string{"--allow-proxied"}},
		{name: "DNS missing is not a proxy", old: "200", next: "200", setup: func(s *renameServer) { s.noDNS = true }, flags: []string{"--allow-proxied"}, want: "not serving over HTTPS yet", added: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newRenameServer(map[string]string{})
			s.answer = renameAnswers(tc.old, tc.next)
			if tc.attached {
				s.domains = append(s.domains, renameNew)
			}
			if tc.setup != nil {
				tc.setup(s)
			}
			code, out := runRename(t, s, tc.flags...)
			if tc.want == "" {
				if code != exitOK || s.redirects[renameOld] != renameNewURL {
					t.Fatalf("code %d redirects %v: %s", code, s.redirects, out)
				}
				return
			}
			if code == exitOK || len(s.redirects) != 0 || !strings.Contains(out, tc.want) {
				t.Fatalf("code %d redirects %v, want %q: %s", code, s.redirects, tc.want, out)
			}
			if got := slices.Contains(s.writes, renameAdd); got != tc.added {
				t.Errorf("added = %v, want %v", got, tc.added)
			}
			open := strings.Contains(out, "stays attached to web and is open") && strings.Contains(out, "apps domains remove web "+renameNew)
			if open != (tc.added || tc.attached) {
				t.Errorf("the message must say when %s stays open: %s", renameNew, out)
			}
		})
	}
}

func TestDomainsRename_ProxiedStopsBeforeVariables(t *testing.T) {
	s := newRenameServer(map[string]string{"APP_URL": renameOldURL})
	s.proxied = true
	code, out := runRename(t, s)
	if code == exitOK || slices.Contains(s.writes, renameSave) || s.env["APP_URL"] != renameOldURL {
		t.Fatalf("code %d writes %v: %s", code, s.writes, out)
	}
}

// Each case fails somewhere after the plan while APP_URL has to move.
func TestDomainsRename_VariablesFail(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(*renameServer)
		want    []string
		env     string // APP_URL at the end
		applied bool   // the new values were sent live
		boot    bool   // the app was restarted with the old values
	}{
		{name: "unhealthy", setup: func(s *renameServer) { s.unhealthy = true },
			want: []string{"did not become healthy", "saved again and a restart was requested", "not known yet"}, env: renameOldURL, applied: true, boot: true},
		{name: "new loops back after the restart", setup: func(s *renameServer) {
			s.answer = renameAnswers("302 /login", "301 "+renameOldURL+"/")
		}, want: []string{"would loop"}, env: renameOldURL, applied: true, boot: true},
		{name: "save refused", setup: func(s *renameServer) { s.refuse[renameSave] = http.StatusForbidden },
			want: []string{"save APP_URL"}, env: renameOldURL},
		{name: "save answer lost", setup: func(s *renameServer) {
			s.lost[renameSave] = true
			s.onSave = func() { s.lost[renameSave] = false }
		}, want: []string{"was lost", "saved again", "was not restarted"}, env: renameOldURL},
		{name: "save never arrived", setup: func(s *renameServer) { s.refuse[renameSave] = http.StatusBadGateway },
			want: []string{"was lost", "none was put back"}, env: renameOldURL},
		{name: "apply refused", setup: func(s *renameServer) { s.refuse[renameApply] = http.StatusConflict },
			want: []string{"apply the new variables", "was not restarted"}, env: renameOldURL, applied: true},
		{name: "apply answer lost", setup: func(s *renameServer) { s.lost[renameApply] = true },
			want: []string{"apply the new variables", "a restart was requested"}, env: renameOldURL, applied: true, boot: true},
		{name: "putting back fails", setup: func(s *renameServer) {
			s.unhealthy = true
			s.onSave = func() { s.refuse[renameSave] = http.StatusInternalServerError }
		}, want: []string{"Putting the old values back failed", "check APP_URL yourself"}, env: renameNewURL, applied: true},
		{name: "somebody saves a secret too", setup: func(s *renameServer) {
			s.onSave = func() { s.extra = []apiclient.PendingChange{{Kind: "secret", Keys: []string{"DB_PASS"}}} }
		}, want: []string{"somebody else saved a change too (secret DB_PASS", "was not restarted"}, env: renameOldURL},
		{name: "somebody saves another variable", setup: func(s *renameServer) {
			s.onSave = func() { s.extra = []apiclient.PendingChange{{Kind: "env", Keys: []string{"FLAG"}}} }
		}, want: []string{"FLAG", "was not restarted"}, env: renameOldURL},
		{name: "somebody changes the same variable", setup: func(s *renameServer) {
			s.onSave = func() { s.env["APP_URL"] = "https://theirs.example.com" }
		}, want: []string{"somebody else changed APP_URL"}, env: "https://theirs.example.com"},
		{name: "no applied snapshot", setup: func(s *renameServer) { s.noSnapshot = true },
			want: []string{"has no record of the variables", "Redeploy the app once", "was not restarted"}, env: renameOldURL},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newRenameServer(map[string]string{"APP_URL": renameOldURL})
			tc.setup(s)
			code, out := runRename(t, s)
			if code == exitOK || len(s.redirects) != 0 || s.env["APP_URL"] != tc.env {
				t.Fatalf("code %d redirects %v env %v: %s", code, s.redirects, s.env, out)
			}
			for _, w := range append(tc.want, "stays attached to web and is open") {
				if !strings.Contains(out, w) {
					t.Errorf("missing %q: %s", w, out)
				}
			}
			if got := slices.Contains(s.writes, renameApply); got != tc.applied {
				t.Errorf("applied = %v, want %v", got, tc.applied)
			}
			if got := slices.Contains(s.writes, renameBoot); got != tc.boot {
				t.Errorf("restarted = %v, want %v", got, tc.boot)
			}
		})
	}
}

func TestDomainsRename_OtherChangeAfterApplyIsNotReleased(t *testing.T) {
	s := newRenameServer(map[string]string{"APP_URL": renameOldURL})
	s.unhealthy = true
	saves := 0
	s.onSave = func() {
		if saves++; saves == 2 {
			s.extra = []apiclient.PendingChange{{Kind: "config", Keys: []string{"port"}}}
		}
	}
	code, out := runRename(t, s)
	if code == exitOK || s.env["APP_URL"] != renameOldURL || slices.Contains(s.writes, renameBoot) || !strings.Contains(out, "would go live too (config port)") {
		t.Fatalf("code %d writes %v: %s", code, s.writes, out)
	}
}

func TestDomainsRename_LostAdd(t *testing.T) {
	s := newRenameServer(map[string]string{})
	s.lost[renameAdd] = true
	code, out := runRename(t, s)
	if code == exitOK || !strings.Contains(out, "may be attached and open") || !strings.Contains(out, "apps domains remove web "+renameNew) {
		t.Fatalf("code %d: %s", code, out)
	}
}

func TestDomainsRename_SettingsStop(t *testing.T) {
	const gate = `{"enabled":true,"provider":"builtin"}`
	cases := []struct {
		name     string
		settings map[string]string // set on old, "new:" keys on new
		appGate  bool
		want     string
		same     bool // the same settings on new let the rename through
	}{
		{name: "tailnet", settings: map[string]string{"reach": `{"mode":"tailnet"}`}, want: "reach mode tailnet", same: true},
		{name: "tunnel", settings: map[string]string{"reach": `{"mode":"tunnel"}`}, want: "reach mode tunnel", same: true},
		{name: "hidden reach override", settings: map[string]string{"reach": `{"mode":"not_applicable"}`}, want: "reach mode not_applicable", same: true},
		{name: "firewall", settings: map[string]string{"waf": `{"waf_enabled":true,"waf_mode":"block"}`}, want: "firewall", same: true},
		{name: "country rules", settings: map[string]string{"policies": `{"policy":{"geo":{"mode":"allow","countries":["DE"]}}}`}, want: "country rules", same: true},
		{name: "unknown country mode", settings: map[string]string{"policies": `{"policy":{"geo":{"mode":"challenge"}}}`}, want: "country rules", same: true},
		{name: "unknown policy", settings: map[string]string{"policies": `{"updated_at":{"mtls":"2026-01-01"}}`}, want: "does not know (mtls)"},
		{name: "maintenance", settings: map[string]string{"maintenance": `{"enabled":true}`}, want: "maintenance mode", same: true},
		{name: "basic auth", settings: map[string]string{"auth": `{"enabled":true}`}, want: "basic auth"},
		{name: "login gate", settings: map[string]string{"auth-gate": gate}, want: "a login gate", same: true},
		{name: "own gate on new replaces the app gate", settings: map[string]string{"new:auth-gate": gate}, appGate: true, want: "replaces the app login gate"},
		{name: "app gate and the same own gate", settings: map[string]string{"auth-gate": gate}, appGate: true, want: "a login gate", same: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newRenameServer(map[string]string{})
			s.appGate = tc.appGate
			s.domains = append(s.domains, renameNew)
			for k, v := range tc.settings {
				if next, ok := strings.CutPrefix(k, "new:"); ok {
					s.settings[renameNew+"/"+next] = v
					continue
				}
				s.settings[renameOld+"/"+k] = v
			}
			code, out := runRename(t, s)
			if code == exitOK || len(s.writes) != 0 || !strings.Contains(out, tc.want) {
				t.Fatalf("code %d writes %v: %s", code, s.writes, out)
			}
			for k, v := range tc.settings {
				s.settings[renameNew+"/"+strings.TrimPrefix(k, "new:")] = v
			}
			if code, out = runRename(t, s); (code == exitOK) != tc.same {
				t.Fatalf("with the same settings on both: code %d: %s", code, out)
			}
		})
	}
}

func TestDomainsRename_UnreadableSettingStops(t *testing.T) {
	s := newRenameServer(map[string]string{})
	s.refuse["GET apps/web/domains/"+renameOld+"/auth-gate"] = http.StatusInternalServerError
	code, out := runRename(t, s)
	if code == exitOK || len(s.writes) != 0 || !strings.Contains(out, "could not read the login gate") {
		t.Fatalf("code %d writes %v: %s", code, s.writes, out)
	}
}

// Pending values are never guessed back, not even when they look like an interrupted rename.
func TestDomainsRename_PendingChangesStop(t *testing.T) {
	for _, saved := range []string{renameNewURL, "https://theirs.example.com"} {
		s := newRenameServer(map[string]string{"APP_URL": renameOldURL})
		s.domains = append(s.domains, renameNew)
		s.env["APP_URL"] = saved
		code, out := runRename(t, s)
		if code == exitOK || len(s.writes) != 0 || !strings.Contains(out, "env APP_URL") || !strings.Contains(out, "change them back") {
			t.Fatalf("code %d writes %v: %s", code, s.writes, out)
		}
	}
}

func TestDomainsRename_KeepOld(t *testing.T) {
	s := newRenameServer(map[string]string{"APP_URL": renameOldURL})
	code, out := runRename(t, s, "--keep-old")
	if code != exitOK || len(s.redirects) != 0 || s.applied["APP_URL"] != renameNewURL {
		t.Fatalf("code %d redirects %v applied %v: %s", code, s.redirects, s.applied, out)
	}
}

func TestDomainsRename_JSON(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*renameServer)
		flags []string
		want  string // the status, empty for an error document
		wrote bool
	}{
		{name: "dry run", flags: []string{"--dry-run"}, want: renameStatusPlanned},
		{name: "renamed", want: renameStatusRenamed, wrote: true},
		{name: "stopped", setup: func(s *renameServer) { s.settings[renameOld+"/maintenance"] = `{"enabled":true}` }, want: renameStatusStopped},
		{name: "failed midway", setup: func(s *renameServer) { s.unhealthy = true }, wrote: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newRenameServer(map[string]string{"APP_URL": renameOldURL})
			if tc.setup != nil {
				tc.setup(s)
			}
			_, stdout, _ := runRenameSplit(t, s, append(tc.flags, "--json")...)
			var doc struct {
				Status string `json:"status"`
				Error  string `json:"error"`
			}
			// Unmarshal fails on a second document.
			if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
				t.Fatalf("not one JSON document: %v: %s", err, stdout)
			}
			if doc.Status != tc.want || (doc.Error != "") != (tc.want == "") || (len(s.writes) > 0) != tc.wrote {
				t.Errorf("got %+v writes %v", doc, s.writes)
			}
		})
	}
}

func TestReplaceHost_WholeHostsOnly(t *testing.T) {
	cases := []struct {
		in, want string
		email    bool
	}{
		{"https://OLD.example.com:8443/a?b=1", "https://new.example.com:8443/a?b=1", false},
		{"old.example.com,my-old.example.com", "new.example.com,my-old.example.com", false},
		{"https://old.example.com.au", "https://old.example.com.au", false},
		{"https://api.old.example.com", "https://api.old.example.com", false},
		{"https%3A%2F%2Fold.example.com%2Fcb", "https%3A%2F%2Fnew.example.com%2Fcb", false},
		{"mail@old.example.com", "mail@old.example.com", true},
		{"postgres://u:p@old.example.com/db", "postgres://u:p@new.example.com/db", false},
		{"see old.example.com.", "see new.example.com.", false},
	}
	for _, tc := range cases {
		got, _, email := replaceHost(tc.in, renameOld, renameNew)
		if got != tc.want || email != tc.email {
			t.Errorf("replaceHost(%q) = %q, %v; want %q, %v", tc.in, got, email, tc.want, tc.email)
		}
	}
}
