package main

import (
	"bytes"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"testing"

	"github.com/glincker/levelrail/internal/clistyle"
)

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

func renderWith(mode clistyle.Mode, err error) string {
	var b bytes.Buffer
	renderError(&b, clistyle.New(mode, false), err)
	return b.String()
}

func TestErrorFormat_Golden(t *testing.T) {
	long := strings.Repeat("x", 300)
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"plain error", errors.New("boom"), "error: boom\n"},
		{"why only", withGuidance(errors.New("could not reach https://d.example.com"), "no answer from port 443"), "error: could not reach https://d.example.com\nwhy:   no answer from port 443\n"},
		{"next only", withGuidance(errors.New("not signed in"), "", "lrail login"), "error: not signed in\nnext:  lrail login\n"},
		{"why and next", withGuidance(errors.New("a"), "b", "lrail doctor"), "error: a\nwhy:   b\nnext:  lrail doctor\n"},
		{"multi next", withGuidance(errors.New("a"), "b", "one", "two"), "error: a\nwhy:   b\nnext:  one\nnext:  two\n"},
		{"wrapped", fmt.Errorf("ctx: %w", withGuidance(errors.New("a"), "b", "c")), "error: ctx: a\nwhy:   b\nnext:  c\n"},
		{"long line not wrapped", withGuidance(errors.New(long), long), "error: " + long + "\nwhy:   " + long + "\n"},
	}
	for _, mode := range []clistyle.Mode{clistyle.ModeNone, clistyle.Mode16, clistyle.ModeTrueColor} {
		for _, tc := range cases {
			t.Run(mode.String()+"/"+tc.name, func(t *testing.T) {
				got := renderWith(mode, tc.err)
				if mode == clistyle.ModeNone {
					if got != tc.want {
						t.Fatalf("got %q want %q", got, tc.want)
					}
					return
				}
				if !strings.Contains(got, "\x1b[") {
					t.Fatalf("expected color in %q", got)
				}
				if plain := ansiRe.ReplaceAllString(got, ""); plain != tc.want {
					t.Fatalf("stripped %q want %q", plain, tc.want)
				}
			})
		}
	}
}

func TestErrorFormat_KeepsExitCode(t *testing.T) {
	inner := &apiError{StatusCode: 403, Message: "no"}
	if got := exitCodeForError(withGuidance(inner, "w", "n")); got != exitAPIError {
		t.Fatalf("exit = %d", got)
	}
	if got := exitCodeForError(withGuidance(errors.New("net"), "w")); got != exitNetwork {
		t.Fatalf("exit = %d", got)
	}
}

func TestErrorFormat_JSONKeepsShape(t *testing.T) {
	var out, errb bytes.Buffer
	reportError(&out, &errb, true, withGuidance(&apiError{StatusCode: 401, Message: "nope"}, "w", "n"))
	if !strings.Contains(out.String(), "nope") || strings.Contains(out.String(), "why:") || strings.Contains(out.String(), "error:") {
		t.Fatalf("json stdout changed: %q", out.String())
	}
	if strings.Contains(errb.String(), "\x1b[") || strings.Contains(errb.String(), "error:") {
		t.Fatalf("json mode stderr must stay plain old text: %q", errb.String())
	}
}

func reportText(t *testing.T, prog string, err error) (string, int) {
	t.Helper()
	old := cliProg
	cliProg = prog
	defer func() { cliProg = old }()
	var out, errb bytes.Buffer
	code := reportError(&out, &errb, false, err)
	if out.Len() != 0 {
		t.Fatalf("stdout must stay empty: %q", out.String())
	}
	return errb.String(), code
}

func TestErrorFormat_TransportPaths(t *testing.T) {
	const srv = "https://deploy.example.com"
	wrap := func(root error) error {
		return fmt.Errorf("request GET %s/api: %w", srv, &url.Error{Op: "Get", URL: srv + "/api", Err: root})
	}
	cases := []struct {
		name string
		err  error
		want []string
	}{
		{"connection refused", wrap(&net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}), []string{"error: could not reach " + srv + "\n", "why:   connection refused", "next:  lrail doctor\n"}},
		{"dns", wrap(&net.DNSError{Name: "deploy.example.com", Err: "no such host"}), []string{"error: could not reach " + srv, `why:   the host name "deploy.example.com" did not resolve`, "next:  lrail doctor"}},
		{"tls", wrap(x509UnknownAuthority()), []string{"error: could not reach " + srv, "why:   the TLS certificate was not trusted", "next:  lrail doctor"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, code := reportText(t, "lrail", tc.err)
			if code != exitNetwork {
				t.Errorf("exit = %d", code)
			}
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in %q", w, got)
				}
			}
		})
	}
}

func TestErrorFormat_StatusPaths(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		msg     string
		want    []string
		wantExt int
	}{
		{"not logged in", 401, "not signed in: no saved login", []string{"error: server returned 401: not signed in", "why:   no saved login or token for this profile", "next:  lrail login"}, exitAPIError},
		{"rejected token", 401, "token expired. next: lrail whoami --json", []string{"error: server returned 401: token expired\n", "why:   the token was rejected", "next:  lrail whoami --json"}, exitAPIError},
		{"forbidden", 403, "needs apps:write", []string{"error: server returned 403", "why:   the token is valid but lacks the ability", "next:  lrail whoami"}, exitAPIError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			saved := pendingSignInFix
			pendingSignInFix = nil
			defer func() { pendingSignInFix = saved }()
			got, code := reportText(t, "lrail", &apiError{StatusCode: tc.status, Message: tc.msg})
			if code != tc.wantExt {
				t.Errorf("exit = %d", code)
			}
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in %q", w, got)
				}
			}
		})
	}
}

func TestErrorFormat_LowDiskNamesCleanup(t *testing.T) {
	got, code := reportText(t, "lrail", &apiError{StatusCode: http.StatusInsufficientStorage, Code: "low_disk", Message: "refused pull: only 10 MiB free"})
	if code != exitAPIError {
		t.Errorf("exit = %d", code)
	}
	for _, w := range []string{"why:   the control plane refused", "next:  lrail disk gc\n", "next:  lrail disk gc --apply"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in %q", w, got)
		}
	}
}

func TestErrorFormat_NodeFullNamesCleanup(t *testing.T) {
	got, code := reportText(t, "lrail", &apiError{StatusCode: http.StatusInsufficientStorage, Code: "node_capacity_critical", Message: "this node is out of room (disk)"})
	if code != exitAPIError {
		t.Errorf("exit = %d", code)
	}
	for _, w := range []string{"why:   the app's server is out of room", "next:  lrail disk gc\n", "next:  lrail disk gc --apply"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in %q", w, got)
		}
	}
}

func TestErrorFormat_RunPaths(t *testing.T) {
	t.Run("unknown command", func(t *testing.T) {
		var out, errb bytes.Buffer
		code := run("lrail", []string{"depoy"}, &out, &errb, envMap())
		got := errb.String()
		if code != exitUsage || out.Len() != 0 {
			t.Fatalf("code=%d out=%q", code, out.String())
		}
		for _, w := range []string{`error: unknown command "depoy"`, "why:   did you mean: lrail deploy?", "next:  lrail --help"} {
			if !strings.Contains(got, w) {
				t.Errorf("missing %q in %q", w, got)
			}
		}
	})
	t.Run("unknown flag", func(t *testing.T) {
		var out, errb bytes.Buffer
		code := run("lrail", []string{"apps", "create", "--nmae", "x"}, &out, &errb, envMap())
		if code == exitOK {
			t.Fatal("want failure")
		}
		for _, w := range []string{"error: unknown flag --nmae", "why:   did you mean: --name", "next:  lrail apps create --help"} {
			if !strings.Contains(errb.String(), w) {
				t.Errorf("missing %q in %q", w, errb.String())
			}
		}
	})
	t.Run("refused through the real client", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		addr := srv.URL
		srv.Close()
		var out, errb bytes.Buffer
		code := run("lrail", []string{"apps", "list", "--api-url", addr, "--token", "t"}, &out, &errb, envMap())
		if code != exitNetwork {
			t.Fatalf("exit = %d, %q", code, errb.String())
		}
		for _, w := range []string{"error: could not reach " + addr, "why:   connection refused", "next:  lrail doctor"} {
			if !strings.Contains(errb.String(), w) {
				t.Errorf("missing %q in %q", w, errb.String())
			}
		}
	})
	t.Run("untrusted tls through the real client", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.NotFoundHandler())
		defer srv.Close()
		var out, errb bytes.Buffer
		code := run("lrail", []string{"apps", "list", "--api-url", srv.URL, "--token", "t"}, &out, &errb, envMap())
		if code != exitNetwork || !strings.Contains(errb.String(), "error: could not reach "+srv.URL) {
			t.Fatalf("exit = %d, %q", code, errb.String())
		}
	})
}

func x509UnknownAuthority() error { return x509.UnknownAuthorityError{} }

func TestErrorNextStepForNamesACommandThatFits(t *testing.T) {
	for _, tc := range []struct {
		status    int
		msg, want string
	}{
		{404, "get database \"x\": database not found", "databases list"},
		{404, "app not found", "apps list"},
		{409, "deploy already running", "status --apps"},
		{429, "slow down", "again"},
		{501, "telemetry is not configured", "doctor"},
		{503, "unavailable", "doctor"},
	} {
		if got := errorNextStepFor(tc.status, tc.msg); !strings.Contains(got, tc.want) {
			t.Errorf("%d %q: next = %q, want it to name %q", tc.status, tc.msg, got, tc.want)
		}
	}
}

func TestAbilityGuidance_NamesSignInForSameProfile(t *testing.T) {
	setTestHome(t, t.TempDir())
	const prog = "levelrail-cli-test-ability"
	if err := writeCredentialsFile(prog, "lab", credentials{APIURL: "https://lab.example.com", Token: "t"}); err != nil {
		t.Fatal(err)
	}
	oldRaw := rawLookupEnv
	t.Cleanup(func() { rawLookupEnv = oldRaw })
	rawLookupEnv = envMap()

	_, next := abilityGuidance(prog, []string{"apps", "delete", "x", "--profile=lab"})
	want := prog + " login --api-url https://lab.example.com --profile lab --force"
	if len(next) < 2 || next[0] != prog+" whoami" || next[1] != want {
		t.Errorf("next = %q, want whoami then %q", next, want)
	}
	why, next := abilityGuidance(prog, []string{"--token", "x", "--profile", "lab"})
	if len(next) != 1 || !strings.Contains(why, "flag --token") {
		t.Errorf("why = %q next = %q, want token wording and whoami only", why, next)
	}
}
