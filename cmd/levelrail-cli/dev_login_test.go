package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/localmode"
)

func TestDevLoginSavesLocalProfileWithoutPrintingSecrets(t *testing.T) {
	var hits, otherHits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { otherHits.Add(1) }))
	defer other.Close()
	const linkToken, session, apiToken = "link-secret", "session-secret", "api-secret"
	var redeemed, loggedOut bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/auth/login-links/redeem":
			var body struct {
				Token string `json:"token"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			redeemed = body.Token == linkToken
			http.SetCookie(w, &http.Cookie{Name: "session_token", Value: session, Path: "/"}) //nolint:gosec // test server
			_, _ = w.Write([]byte(`{}`))
		case "GET /api/v1/iam/policies", "GET /api/v1/iam/policies/p1/attachments":
			_, _ = w.Write([]byte(`[]`))
		case "POST /api/v1/iam/policies":
			_, _ = w.Write([]byte(`{"id":"p1"}`))
		case "POST /api/v1/auth/tokens":
			_, _ = w.Write([]byte(`{"id":"t1","token":"` + apiToken + `"}`))
		case "POST /api/v1/iam/policies/p1/attachments":
			w.WriteHeader(http.StatusNoContent)
		case "POST /api/v1/auth/logout":
			loggedOut = true
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	home := t.TempDir()
	for _, k := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(k, home)
	}
	old := devLoginLinkRun
	defer func() { devLoginLinkRun = old }()
	devLoginLinkRun = func(_ context.Context, _ string, _, args []string) ([]byte, []byte, error) {
		if strings.Contains(strings.Join(args, " "), linkToken) {
			t.Error("secret in arguments")
		}
		return []byte(`{"path":"/login#link=` + linkToken + `"}`), nil, nil
	}
	dir := t.TempDir()
	port := srv.URL[strings.LastIndex(srv.URL, ":")+1:]
	if err := localmode.WriteState(localmode.State{PID: os.Getpid(), ChildPID: os.Getpid(), DataDir: dir, Dashboard: "http://localhost:" + port, Started: time.Now()}); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	code := runDev("levelrail-cli", []string{"login", "--json", "--data-dir", dir, "--bin", os.Args[0]}, &out, &errb, devTestEnv(home))
	if code != exitOK || !redeemed || !loggedOut {
		t.Fatalf("code=%d redeemed=%v loggedOut=%v out=%q err=%q", code, redeemed, loggedOut, out.String(), errb.String())
	}
	for _, secret := range []string{linkToken, session, apiToken} {
		if strings.Contains(out.String()+errb.String(), secret) {
			t.Errorf("output leaked %s", secret)
		}
	}
	creds, err := apiclient.ReadCredentialsFile("levelrail-cli", apiclient.LocalProfile)
	if err != nil || creds.Token != apiToken || creds.APIURL != "http://127.0.0.1:"+port {
		t.Fatalf("saved profile: url=%q id=%q err=%v", creds.APIURL, creds.TokenID, err)
	}

	// The saved token travels to its own origin only, and only while our control plane holds it.
	call := func(target string) error {
		_, err := apiclient.NewClient(target, creds.Token).ListPolicies(context.Background())
		return err
	}
	if err := call(creds.APIURL); err != nil {
		t.Fatalf("own origin: %v", err)
	}
	before := hits.Load()
	if call(other.URL) == nil || call("http://localhost:"+port) == nil {
		t.Error("the token must not reach another origin")
	}
	if err := localmode.WriteState(localmode.State{PID: os.Getpid(), ChildPID: os.Getppid(), DataDir: dir, Started: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if call(creds.APIURL) == nil {
		t.Error("the token must not reach a listener that is not our control plane")
	}
	// A different token value stands in for a new process, which knows only what the file says.
	renamed := creds
	renamed.Token = "renamed-secret"
	if err := writeCredentialsFile("levelrail-cli", "work", renamed); err != nil {
		t.Fatal(err)
	}
	if _, err := apiclient.ReadCredentialsFile("levelrail-cli", "work"); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{creds.APIURL, other.URL} {
		if _, err := apiclient.NewClient(target, renamed.Token).ListPolicies(context.Background()); err == nil {
			t.Errorf("a renamed profile lost its binding: %s", target)
		}
	}
	if hits.Load() != before || otherHits.Load() != 0 {
		t.Errorf("a refused request reached a server: %d %d", hits.Load()-before, otherHits.Load())
	}
}

func TestDevLoginRefusesAForeignListener(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	old := devLoginLinkRun
	defer func() { devLoginLinkRun = old }()
	devLoginLinkRun = func(context.Context, string, []string, []string) ([]byte, []byte, error) {
		t.Error("no link may be minted for a listener that is not ours")
		return []byte(`{"path":"/login#link=x"}`), nil, nil
	}
	for want, child := range map[string]int{"another program may be listening": os.Getppid(), "no running control plane": 0} {
		dir := t.TempDir()
		if err := localmode.WriteState(localmode.State{PID: os.Getpid(), ChildPID: child, DataDir: dir, Dashboard: srv.URL, Started: time.Now()}); err != nil {
			t.Fatal(err)
		}
		var out, errb bytes.Buffer
		if code := runDev("levelrail-cli", []string{"login", "--data-dir", dir, "--bin", os.Args[0]}, &out, &errb, devTestEnv(t.TempDir())); code == exitOK || hits.Load() != 0 || !strings.Contains(errb.String(), want) {
			t.Errorf("want %q: code=%d hits=%d err=%q", want, code, hits.Load(), errb.String())
		}
	}
}
