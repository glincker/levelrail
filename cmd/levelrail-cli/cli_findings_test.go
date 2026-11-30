package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/clitree"
	"github.com/glincker/levelrail/internal/cliupdate"
)

func noEnvFinding(string) (string, bool) { return "", false }

func TestUnknownCommandsShareErrorWhyNext(t *testing.T) {
	cases := [][]string{{"frobnicate"}, {"assets", "frobnicate"}}
	for _, args := range cases {
		var out, errb bytes.Buffer
		if code := run("levelrail-cli", args, &out, &errb, noEnvFinding); code != exitUsage {
			t.Fatalf("%v: exit %d", args, code)
		}
		got := errb.String()
		if !strings.HasPrefix(got, "error: ") || !strings.Contains(got, "unknown command \"frobnicate\"") {
			t.Errorf("%v: head = %q", args, got)
		}
		for _, want := range []string{"why:", "next:"} {
			if !strings.Contains(got, want) {
				t.Errorf("%v: missing %q in %q", args, want, got)
			}
		}
		for _, bad := range []string{"levelrail-cli: unknown", "levelrail-cli assets: unknown", "next step:"} {
			if strings.Contains(got, bad) {
				t.Errorf("%v: legacy text %q in %q", args, bad, got)
			}
		}
	}
}

func TestNotSignedInIsShortAndJSONHasNext(t *testing.T) {
	msg := notSignedInFix("lrail", "default", "https://x.example")
	if strings.Contains(msg, "login --") || len(msg) > 80 {
		t.Errorf("message should be short and not repeat the command: %q", msg)
	}
	pendingSignInFix = signInFixArgv("lrail", "default", "https://x.example")
	t.Cleanup(func() { pendingSignInFix = nil })
	got := newJSONError(&apiError{StatusCode: 401, Message: msg})
	if got.Why == "" || len(got.Next) != 1 || !strings.HasPrefix(got.Next[0], "lrail login") {
		t.Errorf("why %q next %v", got.Why, got.Next)
	}
}

func TestHintsNameOneWhoamiCommand(t *testing.T) {
	if _, ok := clitree.Tree["whoami"]; !ok {
		t.Fatal("whoami is not in the command tree")
	}
	if strings.Contains(nextStepLine("lrail", "default", "https://x.example"), "auth whoami") {
		t.Error("hints must use the top-level whoami")
	}
}

func TestDoctorSkipsDependentChecksWhenDNSFails(t *testing.T) {
	deps, _ := doctorTestDeps(nil, nil)
	deps.LookupIPAddr = func(context.Context, string) ([]net.IPAddr, error) {
		return nil, &net.DNSError{Name: "nope.invalid", IsNotFound: true}
	}
	rep := runDoctorClientChecks(context.Background(), doctorTestInput("https://nope.invalid"), deps)
	failed := 0
	for _, c := range rep.Checks {
		if c.Status == doctorFail {
			failed++
		}
	}
	if failed != 1 || checkByID(t, rep, "dns").Why == "" || len(checkByID(t, rep, "dns").Next) == 0 {
		t.Errorf("want one failure with why and next: %+v", rep.Checks)
	}
	for _, id := range []string{"tls", "api", "version"} {
		if c := checkByID(t, rep, id); c.Status != doctorSkipped || c.Message != "skipped because DNS failed" {
			t.Errorf("%s = %+v", id, c)
		}
	}
}

func TestDoctorVersionUsesCacheOrAsksToSignIn(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(srv.Close)
	deps, _ := doctorTestDeps(srv, nil)
	in := doctorTestInput(srv.URL)
	in.Token, in.Creds = "", credentials{}
	rep := runDoctorClientChecks(context.Background(), in, deps)
	if c := checkByID(t, rep, "version"); c.Message != "sign in to compare" {
		t.Errorf("no cache: %+v", c)
	}
	deps.CachedServerVersion = func(string) string { return "1.5.16" }
	rep = runDoctorClientChecks(context.Background(), in, deps)
	if c := checkByID(t, rep, "version"); c.Status != doctorOK || !strings.Contains(c.Message, "the server is 1.5.16") {
		t.Errorf("cache: %+v", c)
	}
}

func TestOlderCLISuggestsOnlyCloseEdits(t *testing.T) {
	lookup := skewEnv(t, map[string]string{"NO_COLOR": "1"})
	dir, err := configDir("levelrail-cli-test")
	if err != nil {
		t.Fatal(err)
	}
	cliupdate.RecordServerVersion(dir, skewServerURL("levelrail-cli-test", lookup), "1.5.16")
	var out, errb bytes.Buffer
	run("levelrail-cli-test", []string{"dep"}, &out, &errb, lookup)
	got := errb.String()
	if !strings.Contains(got, "this CLI is older than the server, run levelrail-cli-test update") {
		t.Errorf("missing skew line: %q", got)
	}
	if strings.Contains(got, "deploy") {
		t.Errorf("prefix guesses must not be offered when the CLI is older: %q", got)
	}
}

func TestVersionFlagIsAliasOfVersion(t *testing.T) {
	var want, got, errb bytes.Buffer
	if run("levelrail-cli", []string{"version"}, &want, &errb, noEnvFinding) != exitOK {
		t.Fatalf("version failed: %s", errb.String())
	}
	for _, flag := range []string{"--version", "-v"} {
		got.Reset()
		if code := run("levelrail-cli", []string{flag}, &got, &errb, noEnvFinding); code != exitOK || got.String() != want.String() {
			t.Errorf("%s: code %d out %q want %q", flag, code, got.String(), want.String())
		}
	}
}
