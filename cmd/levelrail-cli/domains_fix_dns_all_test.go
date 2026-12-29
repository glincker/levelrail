package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

// fixAllFake is a control plane where each domain's behaviour is set by its first label.
type fixAllFake struct {
	domains []string
	plans   map[string]int
	writes  []string
	calls   []string
}

func (f *fixAllFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	send := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	fail := func(code int, msg string) {
		w.WriteHeader(code)
		send(map[string]string{"error": msg})
	}
	path := r.URL.Path
	parts := strings.Split(strings.TrimPrefix(path, "/api/v1/apps/web/domains/"), "/")
	switch {
	case path == "/api/v1/domains":
		out := []apiclient.DomainResource{{Domain: "auto.sslip.io", ServiceName: "web", Automatic: true}}
		for _, d := range f.domains {
			out = append(out, apiclient.DomainResource{Domain: d, ServiceName: "web", Kind: "app"})
		}
		send(out)
	case strings.HasSuffix(path, "/check"):
		status, verdict := "not_resolving", ""
		switch {
		case hasAnyPrefix(parts[0], "other", "wild", "proxied", "tail", "tunnelroute", "cgnat", "lan"):
			status = "resolves_elsewhere"
		case strings.HasPrefix(parts[0], "unsure"):
			verdict = "unknown"
		case strings.HasPrefix(parts[0], "ok"):
			status = "connected"
		case strings.HasPrefix(parts[0], "site"):
			fail(http.StatusNotFound, "app not found")
			return
		case strings.HasPrefix(parts[0], "unread"):
			fail(http.StatusInternalServerError, "lookup failed")
			return
		}
		host := "192.0.2.1"
		switch {
		case strings.HasPrefix(parts[0], "cgnat"):
			host = "100.101.102.103"
		case strings.HasPrefix(parts[0], "lan"):
			host = "10.0.0.5"
		}
		send(apiclient.DomainCheckResource{Domain: parts[0], Status: status, Verdict: verdict, ResolvedHosts: []string{host}})
	case path == "/api/v1/domains/reach":
		mode := "direct"
		if strings.HasPrefix(r.URL.Query().Get("domain"), "tail") {
			mode = "tailnet"
		}
		send(apiclient.DomainReach{Mode: mode})
	case path == "/api/v1/domains/publish":
		var req apiclient.PublishAppRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch {
		case strings.HasPrefix(req.Hostname, "flaky"):
			fail(http.StatusServiceUnavailable, "tunnel provider down")
			return
		case strings.HasPrefix(req.Hostname, "nofit"):
			fail(http.StatusBadRequest, "no tunnel for this name")
			return
		}
		if !strings.HasPrefix(req.Hostname, "tunnel") {
			send(apiclient.PublishApp{Manual: true})
			return
		}
		if !req.DryRun {
			f.writes = append(f.writes, req.Hostname)
			w.WriteHeader(http.StatusForbidden)
			send(map[string]string{"error": "confirm with a code", "code": "step_up_required"})
			return
		}
		changes := []apiclient.DashboardTunnelChange{{ID: "dns_record", Action: "create"}}
		if strings.HasPrefix(req.Hostname, "tunnelroute") {
			changes = []apiclient.DashboardTunnelChange{{ID: "dns_record", Action: "keep"}, {ID: "route", Action: "create"}}
		}
		send(apiclient.PublishApp{Advice: apiclient.PublishAdvice{Recommended: "tunnel"}, TunnelName: "home", PlanHash: "h", Changes: changes})
	case path == "/api/v1/apps/web/domains/go-live/plan":
		var req apiclient.GoLivePlanRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		name := req.Domain
		f.plans[name]++
		d := apiclient.DomainDNSResult{Domain: name, DNS: "preview", Planned: "created", Provider: "cloudflare",
			Record: &apiclient.DNSRecordResource{Type: "A", Name: name, Value: "203.0.113.9"}}
		switch {
		case strings.HasPrefix(name, "other"):
			d.Planned = "conflict"
			d.Replaced = []apiclient.DNSRecordResource{{Type: "CNAME", Name: name, Value: "host.example.net"}}
		case strings.HasPrefix(name, "nozone"):
			d = apiclient.DomainDNSResult{Domain: name, DNS: "skipped", Message: "no DNS provider is connected"}
		case strings.HasPrefix(name, "moved") && f.plans[name] > 1:
			d.Record.Value = "203.0.113.10"
		case strings.HasPrefix(name, "proxied"):
			d.Planned, d.Proxied = dnsUnchanged, true
		}
		hash := "hash-" + name
		if strings.HasPrefix(name, "nohash") {
			hash = ""
		}
		send(apiclient.GoLivePlanResponse{Plans: []apiclient.GoLiveResult{{App: "web", Domain: name, DNS: []apiclient.DomainDNSResult{d}, PlanHash: hash}}})
	case strings.HasSuffix(path, "/go-live") && r.Method == http.MethodPost:
		name := parts[0]
		f.writes = append(f.writes, name)
		f.calls = append(f.calls, "write "+name)
		var req apiclient.GoLiveRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch {
		case req.PlanHash != "hash-"+name:
			fail(http.StatusBadRequest, "plan hash missing")
		case strings.HasPrefix(name, "stale"):
			fail(http.StatusConflict, "the plan changed since you reviewed it, review it again")
		case strings.HasPrefix(name, "bad"):
			fail(http.StatusBadRequest, "invalid record")
		case strings.HasPrefix(name, "limit"):
			fail(http.StatusTooManyRequests, "slow down")
		case strings.HasPrefix(name, "gone"):
			fail(http.StatusBadGateway, "provider down")
		default:
			res := apiclient.GoLiveResult{RunID: "r1", App: "web", Domain: name, State: goLiveStateLive,
				DNS: []apiclient.DomainDNSResult{{Domain: name, DNS: "created"}}}
			switch {
			case strings.HasPrefix(name, "append"):
				res.DNS[0] = apiclient.DomainDNSResult{Domain: name, DNS: "error", Message: "the DNS provider rejected the record"}
			case strings.HasPrefix(name, "slow"):
				res.State = "pending"
			}
			send(res)
		}
	case strings.HasSuffix(path, "/go-live"):
		f.calls = append(f.calls, "poll "+parts[0])
		send(apiclient.GoLiveResult{App: "web", Domain: parts[0], State: goLiveStateLive})
	default:
		http.NotFound(w, r)
	}
}

func TestRun_DomainsFixDNSAll(t *testing.T) {
	cases := []struct {
		name    string
		domains []string
		args    []string
		code    int
		writes  []string
		status  map[string]string
	}{
		{name: "writes broken, leaves foreign records", domains: []string{"a.test", "b.test", "other.test", "nozone.test", "ok.test", "unread.test"},
			args: []string{"--yes"}, code: exitAPIError, writes: []string{"a.test", "b.test"},
			status: map[string]string{"a.test": fixAllWritten, "b.test": fixAllWritten, "other.test": fixAllLeftAlone, "nozone.test": fixAllCannotFix, "unread.test": fixAllNotChecked}},
		{name: "elsewhere with nothing to replace, proxied and tailnet", domains: []string{"*.w.test", "proxied.test", "tail.test", "wild.test"},
			args: []string{"--yes"}, code: exitAPIError, writes: []string{"*.w.test"},
			status: map[string]string{"*.w.test": fixAllWritten, "proxied.test": fixAllAlreadyRight, "tail.test": fixAllLeftOut, "wild.test": fixAllLeftAlone}},
		{name: "replace writes wildcard cover, never tailnet", domains: []string{"tail.test", "wild.test"}, args: []string{"--yes", "--replace"},
			code: exitAPIError, writes: []string{"wild.test"}, status: map[string]string{"tail.test": fixAllLeftOut, "wild.test": fixAllWritten}},
		{name: "private addresses are never made public", domains: []string{"cgnat.test", "lan.test"}, args: []string{"--yes", "--replace"},
			code: exitAPIError, status: map[string]string{"cgnat.test": fixAllLeftOut, "lan.test": fixAllLeftOut}},
		{name: "failed append stops the run", domains: []string{"append.test", "z.test"}, args: []string{"--yes"},
			code: exitAPIError, writes: []string{"append.test"}, status: map[string]string{"append.test": fixAllFailed, "z.test": fixAllNotRun}},
		{name: "tunnel check failures", domains: []string{"flaky.test", "nofit.test"}, args: []string{"--yes"},
			code: exitAPIError, writes: []string{"nofit.test"}, status: map[string]string{"flaky.test": fixAllNotChecked, "nofit.test": fixAllWritten}},
		{name: "unknown verdict and missing plan hash", domains: []string{"nohash.test", "unsure.test"}, args: []string{"--yes"},
			code: exitAPIError, status: map[string]string{"nohash.test": fixAllCannotFix, "unsure.test": fixAllNotChecked}},
		{name: "missing tunnel route is open work", domains: []string{"tunnelroute.test"}, args: []string{"--yes"},
			code: exitAPIError, writes: []string{"tunnelroute.test"}, status: map[string]string{"tunnelroute.test": fixAllNeedsCode}},
		{name: "replace overwrites what was shown", domains: []string{"other.test"}, args: []string{"--yes", "--replace"},
			code: exitOK, writes: []string{"other.test"}, status: map[string]string{"other.test": fixAllWritten}},
		{name: "changed plan, refused write and tunnel code", domains: []string{"bad.test", "moved.test", "tunnel.test", "z.test"},
			args: []string{"--yes"}, code: exitAPIError, writes: []string{"bad.test", "tunnel.test", "z.test"},
			status: map[string]string{"bad.test": fixAllFailed, "moved.test": fixAllChanged, "tunnel.test": fixAllNeedsCode, "z.test": fixAllWritten}},
		{name: "refused plan hash does not stop the run", domains: []string{"stale.test", "z.test"}, args: []string{"--yes"},
			code: exitAPIError, writes: []string{"stale.test", "z.test"}, status: map[string]string{"stale.test": fixAllChanged, "z.test": fixAllWritten}},
		{name: "static site row is left out", domains: []string{"site.test", "z.test"}, args: []string{"--yes"},
			code: exitAPIError, writes: []string{"z.test"}, status: map[string]string{"site.test": fixAllLeftOut, "z.test": fixAllWritten}},
		{name: "rate limit stops the run", domains: []string{"limit.test", "z.test"}, args: []string{"--yes"},
			code: exitAPIError, writes: []string{"limit.test"}, status: map[string]string{"limit.test": fixAllFailed, "z.test": fixAllNotRun}},
		{name: "no clear answer is not resent", domains: []string{"gone.test", "z.test"}, args: []string{"--yes"},
			code: exitAPIError, writes: []string{"gone.test"}, status: map[string]string{"gone.test": fixAllUnclear, "z.test": fixAllNotRun}},
		{name: "dry run", domains: []string{"a.test"}, args: []string{"--dry-run"}, code: exitOK,
			status: map[string]string{"a.test": fixAllPlanned}},
		{name: "nothing broken", domains: []string{"ok.test"}, code: exitOK, status: map[string]string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fastGoLivePolling(t)
			fake := &fixAllFake{domains: tc.domains, plans: map[string]int{}}
			srv := httptest.NewServer(fake)
			defer srv.Close()

			var stdout, stderr bytes.Buffer
			args := append([]string{"domains", "fix-dns", "--all", "--json", "--api-url", srv.URL}, tc.args...)
			if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != tc.code {
				t.Fatalf("exit = %d, want %d (stdout=%s stderr=%s)", got, tc.code, stdout.String(), stderr.String())
			}
			var rep fixAllReport
			if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
				t.Fatalf("stdout is not one JSON document: %v: %s", err, stdout.String())
			}
			got := map[string]string{}
			for _, r := range rep.Domains {
				got[r.Domain] = r.Status
			}
			if len(got) != len(tc.status) {
				t.Errorf("rows = %v, want %v", got, tc.status)
			}
			for d, want := range tc.status {
				if got[d] != want {
					t.Errorf("%s = %q, want %q", d, got[d], want)
				}
			}
			if !slices.Equal(fake.writes, tc.writes) {
				t.Errorf("writes = %v, want %v", fake.writes, tc.writes)
			}
		})
	}
}

func hasAnyPrefix(s string, prefixes ...string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(s, p) })
}

func TestRun_DomainsFixDNSAllWritesThenWaits(t *testing.T) {
	fastGoLivePolling(t)
	fake := &fixAllFake{domains: []string{"slow1.test", "slow2.test"}, plans: map[string]int{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	args := []string{"domains", "fix-dns", "--all", "--yes", "--api-url", srv.URL}
	if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("exit = %d, want 0 (stdout=%s stderr=%s)", got, stdout.String(), stderr.String())
	}
	want := []string{"write slow1.test", "write slow2.test", "poll slow1.test", "poll slow2.test"}
	if !slices.Equal(fake.calls, want) {
		t.Errorf("calls = %v, want %v", fake.calls, want)
	}
}

func TestRun_DomainsFixDNSSinglePrintsTunnelFailure(t *testing.T) {
	fake := &fixAllFake{plans: map[string]int{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	args := []string{"domains", "fix-dns", "web", "flaky.test", "--dry-run", "--api-url", srv.URL}
	if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("exit = %d, want 0 (stderr=%s)", got, stderr.String())
	}
	if !strings.Contains(stdout.String(), "tunnel not checked: ") {
		t.Errorf("stdout = %q, want the tunnel reason", stdout.String())
	}
}

func TestRun_DomainsFixDNSAllPrintsUndo(t *testing.T) {
	fake := &fixAllFake{domains: []string{"append.test"}, plans: map[string]int{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	args := []string{"domains", "fix-dns", "--all", "--yes", "--api-url", srv.URL}
	if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitAPIError {
		t.Fatalf("exit = %d, want %d (stderr=%s)", got, exitAPIError, stderr.String())
	}
	if !strings.Contains(stdout.String(), "domains go-live undo r1") {
		t.Errorf("stdout = %q, want the undo command", stdout.String())
	}
}

func TestRun_DomainsFixDNSAllRefusals(t *testing.T) {
	fake := &fixAllFake{domains: []string{"a.test"}, plans: map[string]int{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	for name, tc := range map[string]struct {
		args []string
		code int
	}{
		"no terminal without --yes": {[]string{"--all"}, exitValidation},
		"all with a domain":         {[]string{"--all", "web", "a.test"}, exitUsage},
		"all with a code":           {[]string{"--all", "--otp", "000000"}, exitUsage},
		"yes without all":           {[]string{"web", "a.test", "--yes"}, exitUsage},
	} {
		var stdout, stderr bytes.Buffer
		args := append([]string{"domains", "fix-dns", "--api-url", srv.URL}, tc.args...)
		if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != tc.code {
			t.Errorf("%s: exit = %d, want %d (stderr=%s)", name, got, tc.code, stderr.String())
		}
	}
	if len(fake.writes) != 0 {
		t.Errorf("writes = %v, want none", fake.writes)
	}
}

func TestRun_DomainsFixDNSSendsThePlanHash(t *testing.T) {
	fastGoLivePolling(t)
	fake := &fixAllFake{plans: map[string]int{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	if got := run("levelrail-cli-test", []string{"domains", "fix-dns", "web", "a.test", "--api-url", srv.URL}, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("exit = %d, want 0 (stdout=%s stderr=%s)", got, stdout.String(), stderr.String())
	}
	if len(fake.writes) != 1 || fake.writes[0] != "a.test" {
		t.Errorf("writes = %v, want one for a.test", fake.writes)
	}
}
