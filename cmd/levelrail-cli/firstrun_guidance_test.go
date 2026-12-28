package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestStatusGuidanceNeverBlamesATokenThatWasNotSent(t *testing.T) {
	savedFix, savedOther := pendingSignInFix, otherServerAt
	t.Cleanup(func() { pendingSignInFix, otherServerAt = savedFix, savedOther })
	refused := &apiError{StatusCode: http.StatusForbidden, Message: "forbidden"}

	pendingSignInFix, otherServerAt = []string{"lr", "login"}, ""
	why, next, _ := statusGuidance("lr", refused, "")
	if strings.Contains(why, "token is valid") || len(next) != 1 || next[0] != "lr login" {
		t.Fatalf("no saved login: why=%q next=%v", why, next)
	}

	otherServerAt = "http://localhost:8080"
	why, _, _ = statusGuidance("lr", refused, "")
	if !strings.Contains(why, "is not a Levelrail server") {
		t.Fatalf("other server: why=%q", why)
	}
}

func TestSavedProfileForFindsTheMatchingLogin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for name, id := range map[string]string{"default": "inst_a", "other": "inst_b"} {
		if err := writeCredentialsFile(canonicalProg, name, credentials{APIURL: "https://" + name + ".test", Token: "t", InstanceID: id}); err != nil {
			t.Fatal(err)
		}
	}
	if got := savedProfileFor(canonicalProg, "inst_b", "default"); got != "other" {
		t.Fatalf("got %q", got)
	}
	if got := savedProfileFor(canonicalProg, "", "default"); got != "" {
		t.Fatalf("empty id matched %q", got)
	}
}

func TestDesktopModeRefusalNamesOtherServers(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for name, url := range map[string]string{"default": "http://127.0.0.1:8080", "work": "https://work.test"} {
		if err := writeCredentialsFile(canonicalProg, name, credentials{APIURL: url, Token: "t"}); err != nil {
			t.Fatal(err)
		}
	}
	why, next, _ := statusGuidance(canonicalProg, &apiError{StatusCode: http.StatusForbidden, Message: "host not allowed"}, "")
	if why != desktopModeWhy || len(next) != 1 || next[0] != canonicalProg+" profile use work" {
		t.Fatalf("why=%q next=%v", why, next)
	}
}
