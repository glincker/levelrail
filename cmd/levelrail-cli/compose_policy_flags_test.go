package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestRun_ComposePolicyOverrideReachesQuery(t *testing.T) {
	var reqs []recordedReq
	srv := composeFakeServer(t, &reqs)
	defer srv.Close()

	runCLIExpectOK(t, []string{"compose", "deploy", "stack", "-f", writeComposeFixture(t), "--override-policy",
		"--override-policy-reason", "hot fix", "--override-policy-codes", "a,b", "--api-url", srv.URL})

	var raw string
	for _, r := range reqs {
		if r.method == "POST" {
			raw = r.query
		}
	}
	q, err := url.ParseQuery(raw)
	if err != nil {
		t.Fatal(err)
	}
	if q.Get("override_policy") != "true" || q.Get("override_policy_reason") != "hot fix" || q.Get("override_policy_codes") != "a,b" {
		t.Errorf("query = %v, want the policy override", q)
	}
}

func TestRun_ComposeCloneOverrideReachesQuery(t *testing.T) {
	var query url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"app_id":"copy"}`)
	}))
	defer srv.Close()

	runCLIExpectOK(t, []string{"compose", "clone", "stack", "copy", "--override-policy",
		"--override-policy-reason", "hot fix", "--override-policy-codes", "a,b", "--api-url", srv.URL})

	if query.Get("override_policy") != "true" || query.Get("override_policy_reason") != "hot fix" || query.Get("override_policy_codes") != "a,b" {
		t.Errorf("query = %v, want the policy override", query)
	}
}
