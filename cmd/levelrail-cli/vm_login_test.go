package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	testSessionSecret = "sess-secret-value"     //nolint:gosec // a fake value
	testTokenSecret   = "lr_token_secret_value" //nolint:gosec // a fake value
)

// fakeLoginPlane answers the routes vm login uses; real authorization is covered in internal/api.
func fakeLoginPlane(t *testing.T) (port int, seen *[]string) {
	t.Helper()
	seen = &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		switch r.Method + " " + r.URL.Path {
		case "POST /api/desktop/exchange":
			http.SetCookie(w, &http.Cookie{Name: "session_token", Value: testSessionSecret, Path: "/"}) //nolint:gosec // test cookie
			_, _ = w.Write([]byte(`{"expires_at":"2026-12-04T00:00:00Z"}`))
		case "GET /api/v1/instance":
			_, _ = w.Write([]byte(`{"instance_id":"inst-1","fingerprint":"fp","name":"mac"}`))
		case "GET /api/v1/iam/policies":
			_, _ = w.Write([]byte(`[]`))
		case "POST /api/v1/iam/policies":
			_, _ = w.Write([]byte(`{"id":"pol1"}`))
		case "POST /api/v1/auth/tokens":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"tok1","token":"` + testTokenSecret + `","expires_at":"2026-12-04T00:00:00Z"}`))
		case "GET /api/v1/auth/tokens", "GET /api/v1/databases":
			_, _ = w.Write([]byte(`[]`))
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(srv.Close)
	_, p, _ := net.SplitHostPort(srv.Listener.Addr().String())
	n, err := strconv.Atoi(p)
	if err != nil {
		t.Fatal(err)
	}
	return n, seen
}

func loginVM(t *testing.T, port int) (*vmEnv, *fakeLima) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	apiclient.ResetServerPins()
	// The fake control plane is this test process, not an ssh forward.
	t.Cleanup(apiclient.SetLocalForwardCheck(func(context.Context, string) error { return nil }))
	e, f := testVM(t)
	f.token = "dsk_guest_secret"
	if code, _, errs := runVMCmd(e, nil, "init", "--no-start", "--dashboard-port", strconv.Itoa(port), "--ingress-port", "18880"); code != 0 {
		t.Fatalf("init: %s", errs)
	}
	f.status = "Running"
	return e, f
}

func TestVMLoginSavesProfileWithoutPrintingSecrets(t *testing.T) {
	port, seen := fakeLoginPlane(t)
	e, _ := loginVM(t, port)
	code, out, errs := runVMCmd(e, nil, "login", "--json")
	if code != 0 {
		t.Fatalf("login: %s", errs)
	}
	for _, secret := range []string{testSessionSecret, testTokenSecret, "dsk_guest_secret"} {
		if strings.Contains(out+errs, secret) {
			t.Fatalf("output leaks %q:\n%s%s", secret, out, errs)
		}
	}
	var res vmLoginResult
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Profile != "this-mac" || res.APIURL != "http://levelrail.localhost:"+strconv.Itoa(port) {
		t.Fatalf("result %q: %v", out, err)
	}
	dir, err := apiclient.ConfigDir("cli")
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dir, apiclient.CredentialsFileName))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("credentials file: %v %v", st, err)
	}
	creds, err := apiclient.ReadCredentialsFile("cli", "this-mac")
	if err != nil || creds.Token != testTokenSecret || creds.InstanceID != "inst-1" || creds.TokenID != "tok1" || creds.TokenExpiresAt != "2026-12-04T00:00:00Z" {
		t.Fatalf("saved profile: %+v %v", creds.APIURL, err)
	}
	if last := (*seen)[len(*seen)-1]; !strings.HasPrefix(last, "POST /api/v1/auth/logout") {
		t.Errorf("session not ended, last call %q", last)
	}

	var stdout, stderr bytes.Buffer
	if code := run("cli", []string{"databases", "list", "--profile", "this-mac"}, &stdout, &stderr, vmEnvMap(nil)); code != 0 {
		t.Fatalf("databases list: %d %s", code, stderr.String())
	}
	if last := (*seen)[len(*seen)-1]; last != "GET /api/v1/databases Bearer "+testTokenSecret {
		t.Errorf("last call %q", last)
	}

	calls := len(*seen)
	apiclient.ResetServerPins()
	t.Cleanup(apiclient.SetLocalForwardCheck(func(context.Context, string) error { return errors.New("forward not held") }))
	for _, extra := range [][]string{nil, {"--api-url", "http://127.0.0.1:" + strconv.Itoa(port)}} {
		args := append([]string{"databases", "list", "--profile", "this-mac"}, extra...)
		if code := run("cli", args, &stdout, &stderr, vmEnvMap(nil)); code == 0 {
			t.Errorf("%v succeeded without a held forward", args)
		}
	}
	if len(*seen) != calls {
		t.Errorf("requests reached the listener: %v", (*seen)[calls:])
	}
}

func TestVMLoginRefusesUnsafeStates(t *testing.T) {
	port, seen := fakeLoginPlane(t)
	e, f := loginVM(t, port)
	for name, v6 := range map[string]v6State{"unheld": v6Unheld, "foreign": v6Foreign} {
		e.v6 = func(context.Context, int) v6State { return v6 }
		if code, _, _ := runVMCmd(e, nil, "login"); code == 0 {
			t.Errorf("%s: login succeeded", name)
		}
	}
	e.v6 = func(context.Context, int) v6State { return v6Forward }
	f.status = "Stopped"
	if code, _, _ := runVMCmd(e, nil, "login"); code == 0 {
		t.Error("login succeeded on a stopped VM")
	}
	f.status = "Running"
	if code, _, _ := runVMCmd(e, map[string]string{envVMLoginTTLDays: "0"}, "login"); code == 0 {
		t.Error("login accepted a zero lifetime")
	}
	for _, env := range []map[string]string{{envVMLoginTTLDays: "31"}, {envVMLoginTTLDays: "3", envVMLoginTTLMaxDays: "2"}} {
		if code, _, _ := runVMCmd(e, env, "login"); code == 0 {
			t.Errorf("login accepted %v", env)
		}
	}
	theirs := apiclient.Credentials{APIURL: "https://other.example.test", Token: "keep-me"}
	if err := apiclient.WriteCredentialsFile("cli", apiclient.LocalProfile, theirs); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := runVMCmd(e, nil, "login"); code == 0 || !strings.Contains(errs, "already points at") {
		t.Errorf("login replaced another server's profile: %s", errs)
	}
	if got, err := apiclient.ReadCredentialsFile("cli", apiclient.LocalProfile); err != nil || got != theirs {
		t.Errorf("profile changed: %v %v", got.APIURL, err)
	}
	if f.did("shell levelrail -- sudo cat "+vmGuestToken) || len(*seen) != 0 {
		t.Errorf("a refused login read the token or called the server: %v", *seen)
	}
}

func TestVMSidecarCarriesForwardedAppPort(t *testing.T) {
	port, _ := fakeLoginPlane(t)
	e, _ := loginVM(t, port)
	s, err := e.load()
	if err != nil {
		t.Fatal(err)
	}
	if unit := vmSidecar(s).UnitContent; !strings.Contains(unit, "Environment=APP_LOCAL_PUBLIC_HTTP_PORT=18880\n") {
		t.Fatalf("unit lacks the forwarded app port:\n%s", unit)
	}
}

func TestPortForwardExitsWhenStdinCloses(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	old := stdinSource
	stdinSource = inR
	defer func() { stdinSource = old }()
	done := make(chan int, 1)
	go func() {
		var errb bytes.Buffer
		done <- runPortForward("cli", []string{"db/main", "--json", "--exit-on-stdin-close", "--token", "t", "--api-url", "http://127.0.0.1:1"}, outW, &errb, vmEnvMap(nil))
		_ = outW.Close()
	}()
	sc := bufio.NewScanner(outR)
	if !sc.Scan() {
		t.Fatal("no listening line")
	}
	var line struct{ Kind, Name, Listen string }
	if err := json.Unmarshal(sc.Bytes(), &line); err != nil || line.Kind != "database" || line.Name != "main" || !strings.HasPrefix(line.Listen, "127.0.0.1:") {
		t.Fatalf("line %q: %v", sc.Text(), err)
	}
	select {
	case code := <-done:
		t.Fatalf("exited early with %d", code)
	case <-time.After(100 * time.Millisecond):
	}
	_ = inW.Close()
	select {
	case code := <-done:
		if code != exitOK {
			t.Fatalf("exit %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still running after stdin closed")
	}
}
