package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const netTokPath = "/api/v1/auth/tokens"

func runNetworks(t *testing.T, srvURL string, args ...string) (int, string, string) {
	t.Helper()
	return runNetworksEnv(t, envMap(), srvURL, args...)
}

func runNetworksEnv(t *testing.T, lookup func(string) (string, bool), srvURL string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	full := append([]string{"tokens", "networks"}, args...)
	full = append(full, "--username", "admin", "--password", "x", "--api-url", srvURL)
	code := run("levelrail-cli-test", full, &out, &errOut, lookup)
	return code, out.String(), errOut.String()
}

func TestTokenNetworks_ShowUnrestrictedAndRestricted(t *testing.T) {
	srv := fakeSessionAuthServer(t, "GET", netTokPath, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"tok_a","name":"a"},{"id":"tok_b","name":"b","allowed_networks":["10.0.0.0/8","2001:db8::/32"]}]`))
	})
	code, out, errOut := runNetworks(t, srv.URL, "tok_a", "show")
	if code != exitOK || !strings.Contains(out, "unrestricted") {
		t.Fatalf("a: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, _ = runNetworks(t, srv.URL, "tok_b", "show")
	if code != exitOK || !strings.Contains(out, "10.0.0.0/8, 2001:db8::/32") {
		t.Fatalf("b: code=%d out=%q", code, out)
	}
}

func TestTokenNetworks_SetValidatesCIDRsBeforeRequest(t *testing.T) {
	calls := 0
	srv := fakeSessionAuthServer(t, "PUT", netTokPath+"/tok_a/networks", func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body struct {
			AllowedNetworks []string `json:"allowed_networks"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(body)
	})
	for _, bad := range [][]string{{"10.0.0.1/8"}, {"nonsense"}, {}} {
		args := append([]string{"tok_a", "set"}, bad...)
		args = append(args, "--yes")
		if code, _, _ := runNetworks(t, srv.URL, args...); code == exitOK {
			t.Fatalf("%v must fail", bad)
		}
	}
	capEnv := func(k string) (string, bool) { return "2", k == envTokenNetworksMax }
	if code, _, _ := runNetworksEnv(t, capEnv, srv.URL, "tok_a", "set", "10.0.0.0/8", "11.0.0.0/8", "12.0.0.0/8", "--yes"); code == exitOK {
		t.Fatal("over the cap must fail")
	}
	if calls != 0 {
		t.Fatalf("server saw %d requests for invalid input", calls)
	}
	code, out, errOut := runNetworks(t, srv.URL, "tok_a", "set", "10.0.0.0/8", "10.0.0.0/8", "2001:db8::/32", "--yes", "--json")
	if code != exitOK || calls != 1 {
		t.Fatalf("code=%d calls=%d err=%q", code, calls, errOut)
	}
	var res tokenNetworksResult
	if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.AllowedNetworks) != 2 {
		t.Fatalf("deduped result = %q err=%v", out, err)
	}
}

func TestTokenNetworks_SetNeedsConfirmation(t *testing.T) {
	calls := 0
	srv := fakeSessionAuthServer(t, "PUT", netTokPath+"/tok_a/networks", func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"allowed_networks":["10.0.0.0/8"]}`))
	})
	code, _, errOut := runNetworks(t, srv.URL, "tok_a", "set", "10.0.0.0/8")
	if code == exitOK || !strings.Contains(errOut, "--yes") || !strings.Contains(errOut, "locks this token out") || calls != 0 {
		t.Fatalf("code=%d calls=%d err=%q", code, calls, errOut)
	}
}

func TestTokenNetworks_ClearSendsEmptyList(t *testing.T) {
	var raw string
	srv := fakeSessionAuthServer(t, "PUT", netTokPath+"/tok_a/networks", func(w http.ResponseWriter, r *http.Request) {
		var b bytes.Buffer
		_, _ = b.ReadFrom(r.Body)
		raw = b.String()
		_, _ = w.Write([]byte(`{"allowed_networks":[]}`))
	})
	code, out, errOut := runNetworks(t, srv.URL, "tok_a", "clear", "--yes")
	if code != exitOK || strings.TrimSpace(raw) != `{"allowed_networks":[]}` || !strings.Contains(out, "unrestricted") {
		t.Fatalf("code=%d body=%q out=%q err=%q", code, raw, out, errOut)
	}
}

func TestTokenNetworks_JSONOnly(t *testing.T) {
	srv := fakeSessionAuthServer(t, "PUT", netTokPath+"/tok_a/networks", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"allowed_networks":["10.0.0.0/8"]}`))
	})
	code, out, _ := runNetworks(t, srv.URL, "tok_a", "set", "10.0.0.0/8", "--yes", "--json")
	var res tokenNetworksResult
	if code != exitOK || json.Unmarshal([]byte(out), &res) != nil || res.ID != "tok_a" || res.Unrestricted {
		t.Fatalf("stdout must be one JSON object: code=%d out=%q", code, out)
	}
}

func TestTokenNetworks_TokenIDValidated(t *testing.T) {
	for _, id := range []string{"a/b", "a b", "..", "a?x", "a%2f", "tok\x1b[0m"} {
		if validateTokenID(id) == nil {
			t.Fatalf("%q must be refused", id)
		}
	}
	if validateTokenID("tok_01HZ") != nil {
		t.Fatal("plain id refused")
	}
	if code, _, _ := runNetworks(t, "http://127.0.0.1:1", "a/b", "clear", "--yes"); code == exitOK {
		t.Fatal("bad id must fail before any request")
	}
}

func TestTokenNetworks_ProtectedContextGuard(t *testing.T) {
	// The id-first form is not a known tree path, so it fails closed as guarded.
	if isGuardedInvocation([]string{"tokens", "networks", "show", "tok_a"}) {
		t.Error("tokens networks show must be read-only")
	}
	for _, a := range [][]string{
		{"tokens", "networks", "set", "tok_a", "10.0.0.0/8"},
		{"tokens", "networks", "clear", "tok_a"},
		{"tokens", "networks", "tok_a", "set", "10.0.0.0/8"},
		{"tokens", "networks", "tok_a", "clear"},
		{"tokens", "networks", "tok_a", "show"},
	} {
		if !isGuardedInvocation(a) {
			t.Errorf("%v must be guarded", a)
		}
	}
}

func TestTokenNetworks_ServerTextSanitized(t *testing.T) {
	srv := fakeSessionAuthServer(t, "GET", netTokPath, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"tok_a","allowed_networks":["10.0.0.0/8\u001b]0;pwn\u0007"]}]`))
	})
	code, out, _ := runNetworks(t, srv.URL, "tok_a", "show")
	if code != exitOK || strings.ContainsRune(out, 0x1b) || strings.ContainsRune(out, 7) {
		t.Fatalf("code=%d out=%q", code, out)
	}
}
