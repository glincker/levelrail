package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestAppsCandidateCreateWaitsAndPromoteConfirms(t *testing.T) {
	status, confirmed, helpers := "failed", false, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/apps/web/candidate/promote" {
			var body struct {
				Confirm bool `json:"confirm"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			confirmed = body.Confirm
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		if r.Method == http.MethodPost {
			var body struct {
				Helpers bool `json:"with_init_and_sidecars"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			helpers = body.Helpers
		}
		_, _ = w.Write([]byte(`{"app":"web","available":true,"notes":["writes are real"],"candidate":{"id":"c","status":"` + status + `","url":"https://try.example.com","reason":"it broke"}}`))
	}))
	defer srv.Close()
	run := func(args ...string) (int, string) {
		var out, errb bytes.Buffer
		code := runAppsCandidate("lr", append(args, "--api-url", srv.URL, "--token", "t"), &out, &errb, func(string) (string, bool) { return "", false })
		return code, out.String() + errb.String()
	}
	if code, out := run("create", "web", "--image", "a:1", "--wait"); code != exitDeployFailed || !strings.Contains(out, "it broke") {
		t.Fatalf("failed version: code %d, %s", code, out)
	}
	status = "ready"
	if code, out := run("create", "web", "--wait"); code != exitOK || !strings.Contains(out, "https://try.example.com") || !strings.Contains(out, "writes are real") {
		t.Fatalf("ready version: code %d, %s", code, out)
	}
	if helpers {
		t.Fatal("init containers and sidecars must stay out unless asked for")
	}
	if code, out := run("create", "web", "--with-init-and-sidecars"); code != exitOK || !helpers {
		t.Fatalf("opt-in: code %d sent %v, %s", code, helpers, out)
	}
	if code, out := run("promote", "web"); code != exitOK || !confirmed {
		t.Fatalf("promote: code %d confirm %v, %s", code, confirmed, out)
	}
	if code, out := run("list", "web", "--output", "json"); code != exitOK || !strings.Contains(out, "try.example.com") {
		t.Fatalf("list: code %d, %s", code, out)
	}
	if code, _ := run("create", "web", "--image", "a:1", "--ref", "main"); code != exitValidation {
		t.Fatalf("image and ref together: code %d", code)
	}
}

func TestPrintCandidateNamesTheServicesToTry(t *testing.T) {
	var out bytes.Buffer
	printCandidate(&out, "lr", "shop", apiclient.DeployCandidateState{App: "shop", UnavailableReason: "choose one of its services", Services: []apiclient.DeployCandidateService{
		{Name: "shop-api", Service: "api", FromGit: true},
		{Name: "shop-cache", Service: "cache"},
		{Name: "shop-web", Service: "web", FromGit: true, Active: true},
		{Name: "shop-jobs", Service: "jobs", FromGit: true, Reason: "this app serves no HTTP port"},
	}})
	for _, want := range []string{
		"api: lr apps candidate create shop-api\n", "create shop-cache --image REF", "web: on trial", "jobs: not available, this app serves no HTTP port",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output misses %q:\n%s", want, out.String())
		}
	}
}
