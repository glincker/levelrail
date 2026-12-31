package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type exServer struct {
	*httptest.Server
	calls   []string
	bodies  []string
	gate    string
	capBody string
}

func newExServer(t *testing.T) *exServer {
	t.Helper()
	s := &exServer{gate: "open"}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.calls = append(s.calls, r.Method+" "+r.URL.Path)
		b, _ := io.ReadAll(r.Body)
		s.bodies = append(s.bodies, string(b))
		switch {
		case r.URL.Path == "/api/v1/apps/web/supply-chain/exceptions" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"exceptions":[{"id":"ex_1","vuln_id":"CVE-2026-1","owner":"dana\u001b[31m","reason":"no fix","expires_at":"2027-01-01T00:00:00Z","expired":false,"created_at":"2026-11-01T00:00:00Z"}],"max_days":90}`))
		case r.URL.Path == "/api/v1/apps/web/supply-chain/exceptions" && r.Method == http.MethodPost:
			if s.capBody != "" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(s.capBody))
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"ex_2","vuln_id":"CVE-2026-2","owner":"dana","reason":"r","expires_at":"2026-12-20T00:00:00Z","expired":false,"created_at":"2026-11-30T00:00:00Z"}`))
		case r.URL.Path == "/api/v1/apps/web/supply-chain/exceptions/ex_1" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/api/v1/settings/runtime/"+scanGateFailureKey && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"key":"` + scanGateFailureKey + `","kind":"string","value":"` + s.gate + `","source":"default","risk":"weakens_security"}`))
		case r.URL.Path == "/api/v1/settings/runtime/"+scanGateFailureKey && r.Method == http.MethodPut:
			var in struct{ Value string }
			_ = json.Unmarshal(b, &in)
			s.gate = in.Value
			_, _ = w.Write([]byte(`{"key":"` + scanGateFailureKey + `","kind":"string","value":"` + s.gate + `","source":"saved","risk":"weakens_security"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func pinClock(t *testing.T) {
	t.Helper()
	old := scanNow
	scanNow = func() time.Time { return time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { scanNow = old })
}

func TestScanExceptions_ListAddRemove(t *testing.T) {
	pinClock(t)
	srv := newExServer(t)
	code, out, errOut := runSC(t, "apps", "scan", "exceptions", "list", "web", "--api-url", srv.URL)
	if code != exitOK || !strings.Contains(out, "CVE-2026-1") || !strings.Contains(out, "live") || !strings.Contains(out, "max expiry: 90 days") {
		t.Fatalf("list: %d %q %q", code, out, errOut)
	}
	if strings.ContainsRune(out, 0x1b) {
		t.Fatalf("escape leaked: %q", out)
	}
	code, out, errOut = runSC(t, "apps", "scan", "exceptions", "add", "web", "--api-url", srv.URL, "--cve", "CVE-2026-2", "--owner", "dana", "--reason", "r", "--expires", "2026-12-20")
	if code != exitOK || !strings.Contains(out, "added ex_2") {
		t.Fatalf("add: %d %q %q", code, out, errOut)
	}
	if body := srv.bodies[len(srv.bodies)-1]; !strings.Contains(body, `"vuln_id":"CVE-2026-2"`) || !strings.Contains(body, `"expires_at":"2026-12-20T23:59:59Z"`) {
		t.Fatalf("add body %s", body)
	}
	code, out, errOut = runSC(t, "apps", "scan", "exceptions", "remove", "web", "ex_1", "--yes", "--api-url", srv.URL)
	if code != exitOK || !strings.Contains(out, "removed ex_1") {
		t.Fatalf("remove: %d %q %q", code, out, errOut)
	}
}

func TestScanExceptions_AddRequiresOwnerReasonExpiry(t *testing.T) {
	pinClock(t)
	srv := newExServer(t)
	code, _, errOut := runSC(t, "apps", "scan", "exceptions", "add", "web", "--api-url", srv.URL, "--cve", "CVE-1")
	if code == exitOK || !strings.Contains(errOut, "--owner") || !strings.Contains(errOut, "--reason") || !strings.Contains(errOut, "--expires") {
		t.Fatalf("want missing flags named: %d %q", code, errOut)
	}
	if len(srv.calls) != 0 {
		t.Fatalf("no request expected: %v", srv.calls)
	}
}

func TestScanExceptions_PastExpiryRefusedClientSide(t *testing.T) {
	pinClock(t)
	srv := newExServer(t)
	code, _, errOut := runSC(t, "apps", "scan", "exceptions", "add", "web", "--api-url", srv.URL, "--cve", "CVE-1", "--owner", "o", "--reason", "r", "--expires", "2026-01-01")
	if code == exitOK || !strings.Contains(errOut, "in the past") || len(srv.calls) != 0 {
		t.Fatalf("%d %q calls=%v", code, errOut, srv.calls)
	}
	code, _, errOut = runSC(t, "apps", "scan", "exceptions", "add", "web", "--api-url", srv.URL, "--cve", "CVE-1", "--owner", "o", "--reason", "r", "--expires", "next week")
	if code == exitOK || !strings.Contains(errOut, "not a date") || len(srv.calls) != 0 {
		t.Fatalf("%d %q", code, errOut)
	}
}

func TestScanExceptions_ServerCapErrorShownPlainly(t *testing.T) {
	pinClock(t)
	srv := newExServer(t)
	srv.capBody = `{"error":"expiry is more than 90 days away","code":"exception_expiry_too_far"}`
	code, _, errOut := runSC(t, "apps", "scan", "exceptions", "add", "web", "--api-url", srv.URL, "--cve", "CVE-1", "--owner", "o", "--reason", "r", "--expires", "400d")
	if code == exitOK || !strings.Contains(errOut, "more than 90 days") {
		t.Fatalf("%d %q", code, errOut)
	}
	posts := 0
	for _, c := range srv.calls {
		if strings.HasPrefix(c, "POST") {
			posts++
		}
	}
	if posts != 1 {
		t.Fatalf("must not retry, got %d posts", posts)
	}
}

func TestSupplyChainGate_ShowAndSet(t *testing.T) {
	srv := newExServer(t)
	code, out, errOut := runSC(t, "supply-chain", "gate", "show", "--api-url", srv.URL)
	if code != exitOK || !strings.Contains(out, "open") || !strings.Contains(out, "source: default") {
		t.Fatalf("show: %d %q %q", code, out, errOut)
	}
	code, out, errOut = runSC(t, "supply-chain", "gate", "set", "closed", "--yes", "--api-url", srv.URL)
	if code != exitOK || srv.gate != "closed" || !strings.Contains(out, "applied live") {
		t.Fatalf("set: %d %q %q gate=%s", code, out, errOut, srv.gate)
	}
}

func TestSupplyChainGate_SetSameValueNoop(t *testing.T) {
	srv := newExServer(t)
	code, out, _ := runSC(t, "supply-chain", "gate", "set", "open", "--yes", "--api-url", srv.URL)
	if code != exitOK || !strings.Contains(out, "already open") {
		t.Fatalf("%d %q", code, out)
	}
	for _, c := range srv.calls {
		if strings.HasPrefix(c, "PUT") {
			t.Fatalf("no write expected: %v", srv.calls)
		}
	}
}

func TestSupplyChainGate_SetClosedConfirmationText(t *testing.T) {
	srv := newExServer(t)
	code, _, errOut := runSC(t, "supply-chain", "gate", "set", "closed", "--api-url", srv.URL)
	if code == exitOK || !strings.Contains(errOut, "blocked when the scan fails") || !strings.Contains(errOut, "--yes") {
		t.Fatalf("%d %q", code, errOut)
	}
	if srv.gate != "open" {
		t.Fatal("must not write without confirmation")
	}
}

func TestSupplyChain_JSONOnlyOnStdout(t *testing.T) {
	pinClock(t)
	srv := newExServer(t)
	for _, args := range [][]string{
		{"apps", "scan", "exceptions", "list", "web"},
		{"apps", "scan", "exceptions", "add", "web", "--cve", "CVE-2026-2", "--owner", "dana", "--reason", "r", "--expires", "2026-12-20"},
		{"apps", "scan", "exceptions", "remove", "web", "ex_1", "--yes"},
		{"supply-chain", "gate", "show"},
		{"supply-chain", "gate", "set", "closed", "--yes"},
	} {
		code, out, errOut := runSC(t, append(args, "--json", "--api-url", srv.URL)...)
		var v any
		if code != exitOK || json.Unmarshal([]byte(out), &v) != nil || errOut != "" {
			t.Fatalf("%v: %d out=%q err=%q", args, code, out, errOut)
		}
	}
}

func TestSupplyChain_ProtectedContextGuardsMutations(t *testing.T) {
	guarded := [][]string{
		{"apps", "scan", "exceptions", "add", "web", "--cve", "x"},
		{"apps", "scan", "exceptions", "remove", "web", "ex_1"},
		{"apps", "scan", "exceptions", "import", "web", "vex.json"},
		{"supply-chain", "gate", "set", "closed"},
	}
	for _, a := range guarded {
		if !isGuardedInvocation(a) {
			t.Errorf("%v must be guarded", a)
		}
	}
	for _, a := range [][]string{{"apps", "scan", "exceptions", "list", "web"}, {"supply-chain", "gate", "show"}} {
		if isGuardedInvocation(a) {
			t.Errorf("%v must be read-only", a)
		}
	}
}
