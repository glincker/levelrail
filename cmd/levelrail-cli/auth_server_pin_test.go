package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func identityTestServer(id, finger string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/instance" {
			_, _ = w.Write([]byte(`{"instance_id":"` + id + `","name":"Test","fingerprint":"` + finger + `"}`))
			return
		}
		http.NotFound(w, r)
	}))
}

func TestCheckLoginServer_RefusesPinnedProfileWithoutReauth(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv := identityTestServer("inst_BBBBBBBBBBBBBBBB", "cccc-dddd")
	defer srv.Close()
	pinned := credentials{APIURL: srv.URL, Token: "t", InstanceID: "inst_AAAAAAAAAAAAAAAA", Fingerprint: "aaaa-bbbb", ServerName: "Alpha"}
	if err := writeCredentialsFile("cli", "default", pinned); err != nil {
		t.Fatal(err)
	}

	var stderr bytes.Buffer
	_, err := checkLoginServer("cli", "default", srv.URL, false, &stderr)
	if err == nil || !strings.Contains(err.Error(), "is pinned to") {
		t.Fatalf("err = %v, want the pin mismatch", err)
	}
	var ce *cliError
	if !errors.As(err, &ce) || len(ce.Next) != 2 || !strings.HasPrefix(ce.Next[0], "cli login --api-url "+srv.URL+" --profile ") || ce.Next[1] != "cli auth login --reauth --profile default" {
		t.Fatalf("next = %+v, want separate-profile login first then reauth, each standing alone", ce)
	}
	for _, n := range ce.Next {
		if strings.ContainsAny(n, "()") {
			t.Fatalf("next line %q must be pasteable", n)
		}
	}
	info, err := checkLoginServer("cli", "default", srv.URL, true, &stderr)
	if err != nil || info == nil || !strings.Contains(stderr.String(), "cccc-dddd") {
		t.Fatalf("with --reauth: info=%v err=%v stderr=%q, want pass and fingerprint printed", info, err, stderr.String())
	}
}

func TestConfirmTrust_PinsOnYesAndRefusesNonInteractive(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := writeCredentialsFile("cli", "default", credentials{APIURL: "http://x", Token: "t"}); err != nil {
		t.Fatal(err)
	}
	req := apiclient.TrustRequest{Prog: "cli", Profile: "default", URL: "http://x", Info: apiclient.InstanceInfo{InstanceID: "inst_AAAAAAAAAAAAAAAA", Name: "Alpha", Fingerprint: "aaaa-bbbb"}}
	var stderr bytes.Buffer

	if err := confirmTrust("cli", req, false, false, strings.NewReader(""), &stderr); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("non-interactive without --yes: err = %v, want refusal", err)
	}
	if got, _ := readCredentialsFile("cli", "default"); got.InstanceID != "" {
		t.Fatal("nothing may be pinned without confirmation")
	}
	if err := confirmTrust("cli", req, true, false, strings.NewReader(""), &stderr); err != nil {
		t.Fatalf("--yes: %v", err)
	}
	if got, _ := readCredentialsFile("cli", "default"); got.InstanceID != "inst_AAAAAAAAAAAAAAAA" || got.Token != "t" {
		t.Fatalf("pinned creds = %+v", got)
	}
	if err := confirmTrust("cli", req, false, true, strings.NewReader("n\n"), &stderr); err == nil {
		t.Fatal("answering n must decline")
	}
}

func TestProfileNameFromURL(t *testing.T) {
	if got := profileNameFromURL("https://Dash.Example.com:8443"); got != "dash-example-com" {
		t.Fatalf("got %q", got)
	}
}

func TestStatusGuidance_NeedsRootExplainsHow(t *testing.T) {
	why, next, ok := statusGuidance("lrail", &apiError{StatusCode: 403, Message: "token lacks the required ability (needs root)"}, "")
	if !ok || !strings.Contains(why, "device logins and normal tokens cannot") || len(next) != 2 || !strings.Contains(next[0], "dashboard") || !strings.Contains(next[1], "--token") {
		t.Fatalf("why=%q next=%v", why, next)
	}
}

func TestCheckCleartextHTTP_SuggestsHTTPSHost(t *testing.T) {
	err := apiclient.CheckCleartextHTTP("http://203.0.113.5:8080", false, func(string) (string, bool) { return "", false })
	if err == nil || !strings.Contains(err.Error(), "try https://203.0.113.5 (same host, no port)") || !strings.Contains(err.Error(), "private network you trust") {
		t.Fatalf("err = %v", err)
	}
}

func TestStatusGuidance_NamedNotFoundSkipsSkewHint(t *testing.T) {
	if _, _, ok := statusGuidance("lrail", &apiError{StatusCode: 404, Message: "build not found"}, ""); ok {
		t.Fatal("a named missing build must not get the version skew explanation")
	}
}
