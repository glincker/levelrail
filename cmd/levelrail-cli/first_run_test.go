package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFirstRunLoginArgs(t *testing.T) {
	tests := []struct {
		name       string
		apiURL     string
		wantDevice bool
	}{
		{"https needs no device flow", "https://deploy.example.com", false},
		{"loopback http is fine", "http://localhost:8080", false},
		{"loopback ip is fine", "http://127.0.0.1:8080", false},
		{"remote http needs the device flow", "http://203.0.113.7:8080", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := strings.Join(firstRunLoginArgs(tt.apiURL, "default"), " ")
			if has := strings.Contains(got, "--device"); has != tt.wantDevice {
				t.Fatalf("args %q: device flag = %v, want %v", got, has, tt.wantDevice)
			}
			if !strings.Contains(got, "--api-url "+tt.apiURL) {
				t.Fatalf("args %q missing the server URL", got)
			}
		})
	}
}

func TestOfferFirstRunLogin_Declined(t *testing.T) {
	var stdout, stderr bytes.Buffer
	_, _, ok := offerFirstRunLogin("lr-test", "default", "http://localhost:8080", envMap(), strings.NewReader("n\n"), &stdout, &stderr)
	if ok {
		t.Fatal("declining must not sign in")
	}
	if !strings.Contains(stderr.String(), "Sign in now?") {
		t.Fatalf("stderr = %q, want the sign-in question", stderr.String())
	}
}

func TestRun_NoCredentialsNamesTheFix(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"authentication required"}`))
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	run("levelrail-cli-test", []string{"apps", "list", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	for _, want := range []string{"not signed in", "login --api-url " + srv.URL, "--token"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr = %q, want it to contain %q", stderr.String(), want)
		}
	}
}

func TestRun_AppsDeploysRollbackAlias(t *testing.T) {
	var stdout, stderr bytes.Buffer
	run("levelrail-cli-test", []string{"apps", "deploys", "rollback", "-h"}, &stdout, &stderr, envMap())
	if strings.Contains(stderr.String(), "unknown apps deploys subcommand") {
		t.Fatalf("rollback must be an alias of rollback-to, got %q", stderr.String())
	}
}

func TestSetup_FirstRunFlow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var gotArgs []string
	orig := setupLogin
	t.Cleanup(func() { setupLogin = orig })
	setupLogin = func(_ string, args []string, _, _ io.Writer, _ func(string) (string, bool), _ io.Reader) int {
		gotArgs = args
		return exitOK
	}
	var out, errb bytes.Buffer
	code := runSetupFlow("lr", nil, &out, &errb, envMap(), strings.NewReader("https://deploy.example.com\n"), true, true)
	if code != exitOK {
		t.Fatalf("exit = %d, stderr %q", code, errb.String())
	}
	if !strings.Contains(strings.Join(gotArgs, " "), "--api-url https://deploy.example.com") {
		t.Errorf("login args = %v", gotArgs)
	}
	for _, want := range []string{"lr doctor", "lr up", "lr ls", "▟█"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q: %q", want, out.String())
		}
	}
	out.Reset()
	runSetupFlow("lr", []string{"--api-url", "https://x.example.com"}, &out, &errb, envMap(), strings.NewReader(""), false, true)
	if strings.Contains(out.String(), "▀") {
		t.Error("logo must print once")
	}
	if code := runSetupFlow("lr", nil, &out, &errb, envMap(), strings.NewReader(""), false, false); code != exitUsage {
		t.Errorf("no terminal and no flags must be a usage error, got %d", code)
	}
}

func TestSetup_FirstRunMakesNoReleaseFeedCall(t *testing.T) {
	if !hintSkipVerbs["setup"] {
		t.Fatal("setup must never start the update hint: first run only contacts the configured server")
	}
}

func TestBannerInfo_TechnicalLinesOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	info := bannerInfo("levelrail-cli-test", "https://api.example.com/")
	if len(info) < 2 || !strings.HasPrefix(info[0], "Levelrail CLI ") || info[1] != "api.example.com" {
		t.Fatalf("banner info = %q", info)
	}
	for _, l := range info {
		if strings.Contains(l, "Studios") {
			t.Fatalf("no marketing text beside the mark: %q", l)
		}
	}
	if got := shortPath("/a/very/long/path/to/some/project/folder", 20); got != "~/…/project/folder" && !strings.HasSuffix(got, "project/folder") {
		t.Fatalf("shortPath = %q", got)
	}
}
