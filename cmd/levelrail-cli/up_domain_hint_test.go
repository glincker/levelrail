package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUpDomainPrintsDNSRecord(t *testing.T) {
	_, fake := newFakeUp(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/domains") {
			_, _ = io.WriteString(w, `{"changed":true,"domains":["shop.example.com"],"hints":[{"domain":"shop.example.com","dns":{"status":"mismatch","found":["198.51.100.7"],"expected":["203.0.113.10"],"record":{"type":"A","name":"shop.example.com","value":"203.0.113.10"}}}]}`)
			return
		}
		fake.Config.Handler.ServeHTTP(w, r)
	}))
	defer srv.Close()

	code, _, errOut := runUpCLI(t, srv, newUpProject(t), "--allow-unpushed", "--domain", "shop.example.com")
	if code != exitOK {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if want := "Add record: A shop.example.com -> 203.0.113.10"; !strings.Contains(errOut, want) {
		t.Errorf("stderr lacks %q:\n%s", want, errOut)
	}
}

func TestCertNoteNamesDomainsCheck(t *testing.T) {
	for _, state := range []string{certPending, certFailed} {
		got := certNote("levelrail-cli-test", "https://shop.example.com:8443", state)
		if want := "levelrail-cli-test domains check shop.example.com"; !strings.Contains(got, want) {
			t.Errorf("certNote(%s) = %q, want %q", state, got, want)
		}
	}
}
