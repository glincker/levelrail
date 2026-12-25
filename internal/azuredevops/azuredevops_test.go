package azuredevops

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/webhook"
)

const pushBody = `{"eventType":"git.push","resource":{
 "commits":[{"commitId":"bbb","comment":"fix login","author":{"name":"Jane","date":"2026-11-07T10:00:00Z"}}],
 "refUpdates":[{"name":"refs/heads/main","oldObjectId":"aaa","newObjectId":"bbb"}],
 "repository":{"name":"app","remoteUrl":"https://acme@dev.azure.com/acme/Shop/_git/app","webUrl":"https://dev.azure.com/acme/Shop/_git/app","project":{"name":"Shop"}}}}`

func TestParsePushEvent(t *testing.T) {
	if !IsPushPayload([]byte(pushBody)) || IsPushPayload([]byte(`{"ref":"refs/heads/x"}`)) {
		t.Fatal("IsPushPayload misclassified a body")
	}
	ev, err := ParsePushEvent([]byte(pushBody))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Ref != "refs/heads/main" || ev.After != "bbb" || ev.Before != "aaa" || ev.HeadAuthor != "Jane" {
		t.Fatalf("event = %+v", ev)
	}
	if len(ev.RepoNames) != 1 || ev.RepoNames[0] != "Shop/app" || ev.RepoURLs[0] != "https://dev.azure.com/acme/Shop/_git/app" {
		t.Fatalf("repo identity = %v %v", ev.RepoNames, ev.RepoURLs)
	}
	tag := `{"eventType":"git.push","resource":{"refUpdates":[{"name":"refs/tags/v1","newObjectId":"ccc"}]}}`
	if _, err := ParsePushEvent([]byte(tag)); !errors.Is(err, webhook.ErrPushEventFieldsMissing) {
		t.Fatalf("tag push err = %v", err)
	}
}

func TestVerifyBasicAuth(t *testing.T) {
	good := http.Header{"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte(WebhookUser+":s3"))}}
	bad := http.Header{"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte(WebhookUser+":nope"))}}
	if !VerifyBasicAuth("s3", good) || VerifyBasicAuth("s3", bad) || VerifyBasicAuth("s3", http.Header{}) || VerifyBasicAuth("", good) {
		t.Fatal("basic auth verification wrong")
	}
}

func TestClientUserReposBranches(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != authHeader("pat") {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/acme/_apis/connectionData":
			_, _ = w.Write([]byte(`{"authenticatedUser":{"id":"u1","providerDisplayName":"Jane"}}`))
		case "/acme/_apis/git/repositories":
			_, _ = w.Write([]byte(`{"value":[{"id":"r1","name":"app","defaultBranch":"refs/heads/main","remoteUrl":"https://acme@dev.azure.com/acme/Shop/_git/app","project":{"id":"p1","name":"Shop","visibility":"private"}},{"id":"r2","name":"old","isDisabled":true,"project":{"name":"Shop"}}]}`))
		case "/acme/Shop/_apis/git/repositories/app/refs":
			_, _ = w.Write([]byte(`{"value":[{"name":"refs/heads/main","objectId":"bbb"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c, base := &Client{HTTP: srv.Client()}, srv.URL+"/acme"
	ctx := context.Background()

	acct, err := c.CurrentUser(ctx, base, "pat")
	if err != nil || acct.ID != "acme/u1" || acct.Login != "Jane" {
		t.Fatalf("CurrentUser = %+v, %v", acct, err)
	}
	repos, _, err := c.ListRepos(ctx, base, "pat", gitprovider.ListOptions{})
	if err != nil || len(repos) != 1 || repos[0].FullName != "Shop/app" || repos[0].DefaultBranch != "main" || repos[0].CloneURL != "https://dev.azure.com/acme/Shop/_git/app" {
		t.Fatalf("ListRepos = %+v, %v", repos, err)
	}
	bs, err := c.ListBranches(ctx, base, "pat", "Shop/app")
	if err != nil || len(bs) != 1 || bs[0].Name != "main" || bs[0].CommitSHA != "bbb" {
		t.Fatalf("ListBranches = %+v, %v", bs, err)
	}
	if _, err := c.CurrentUser(ctx, base, "wrong"); err == nil {
		t.Fatal("bad token accepted")
	}
}

func TestRepoWebhookLookupAndDelete(t *testing.T) {
	const hooks = "/acme/_apis/hooks/subscriptions"
	var deleted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodDelete:
			deleted = append(deleted, r.URL.Path)
		case r.URL.Path == hooks:
			_, _ = w.Write([]byte(`{"value":[{"id":"s0","eventType":"git.push","publisherInputs":{"projectId":"p1","repository":"r2"},"consumerInputs":{"url":"https://cp/h"}},{"id":"s1","eventType":"git.push","publisherInputs":{"projectId":"p1","repository":""},"consumerInputs":{"url":"https://cp/h"}},{"id":"s2","eventType":"git.push","publisherInputs":{"projectId":"p1","repository":"r1"},"consumerInputs":{"url":"https://cp/h"}},{"id":"s3","eventType":"git.pullrequest.created","publisherInputs":{"projectId":"p1","repository":"r1"},"consumerInputs":{"url":"https://cp/h"}},{"id":"s4","eventType":"git.pullrequest.updated","publisherInputs":{"projectId":"p1","repository":"r1","notificationType":"PushNotification"},"consumerInputs":{"url":"https://cp/h"}},{"id":"s5","eventType":"git.pullrequest.updated","publisherInputs":{"projectId":"p1","repository":"r1","notificationType":"StatusUpdateNotification"},"consumerInputs":{"url":"https://cp/h"}},{"id":"p0","eventType":"git.push","publisherInputs":{"projectId":"p1","repository":"r1"},"consumerInputs":{"url":"https://cp/partial"}}]}`))
		case r.URL.Path == "/acme/Shop/_apis/git/repositories/app":
			_, _ = w.Write([]byte(`{"id":"r1","name":"app","project":{"id":"p1","name":"Shop"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client()}
	for hookURL, want := range map[string]bool{"https://cp/h": true, "https://cp/partial": false, "https://cp/none": false} {
		if got, err := c.HasRepoWebhook(t.Context(), srv.URL+"/acme", "pat", "Shop/app", hookURL); err != nil || got != want {
			t.Errorf("exists(%s) = %v, %v, want %v", hookURL, got, err, want)
		}
		if err := c.DeleteRepoWebhook(t.Context(), srv.URL+"/acme", "pat", "Shop/app", hookURL); err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(deleted)
	want := []string{hooks + "/p0", hooks + "/s2", hooks + "/s3", hooks + "/s4", hooks + "/s5"}
	if !slices.Equal(deleted, want) {
		t.Errorf("deleted = %v, want only our hook", deleted)
	}
}
