package azuredevops

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/webhook"
)

func prBody(event, status, sha string) string {
	return `{"eventType":"` + event + `","resource":{"pullRequestId":7,"status":"` + status + `","sourceRefName":"refs/heads/feat/x","targetRefName":"refs/heads/main",
 "lastMergeSourceCommit":{"commitId":"` + sha + `"},"repository":{"name":"app","project":{"name":"Shop"}}}}`
}

func TestParsePullRequestEvent(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       webhook.PullRequestAction
		err        bool
	}{
		{"created", prBody(pullRequestCreatedType, "active", "abc"), webhook.PullRequestOpened, false},
		{"updated", prBody(pullRequestUpdatedType, "active", "abc"), webhook.PullRequestSynchronize, false},
		{"completed", prBody(pullRequestUpdatedType, "completed", ""), webhook.PullRequestClosed, false},
		{"abandoned", prBody(pullRequestUpdatedType, "abandoned", "abc"), webhook.PullRequestClosed, false},
		{"active without a commit", prBody(pullRequestUpdatedType, "active", ""), "", true},
		{"unknown status", prBody(pullRequestUpdatedType, "notSet", "abc"), "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev, err := ParsePullRequestEvent([]byte(tc.body))
			if tc.err {
				if !errors.Is(err, webhook.ErrPullRequestEventFieldsMissing) {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil || ev.Action != tc.want || ev.Number != 7 || ev.HeadRef != "feat/x" || ev.BaseRef != "main" || ev.BaseRepoFullName != "Shop/app" {
				t.Fatalf("event = %+v, err = %v", ev, err)
			}
			if !ev.IsFork() {
				t.Fatal("a delivery alone must read as a fork")
			}
		})
	}
	if IsPullRequestPayload([]byte(pushBody)) || EventType([]byte(`{"eventType":"build.complete"}`)) != "" {
		t.Fatal("another event was taken for a pull request")
	}
}

func TestGetPullRequestNamesTheFork(t *testing.T) {
	for fork, want := range map[string]string{
		``: "Shop/app",
		`,"forkSource":{"repository":{"name":"app.jane","project":{"name":"Shop"}}}`: "Shop/app.jane",
		`,"forkSource":{}`: "",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/acme/Shop/_apis/git/repositories/app/pullRequests/7" {
				http.NotFound(w, r)
				return
			}
			_, _ = io.WriteString(w, `{"pullRequestId":7,"status":"active","isDraft":true,"repository":{"name":"app","project":{"name":"Shop"}}`+fork+`}`)
		}))
		pr, err := (&Client{HTTP: srv.Client()}).GetPullRequest(t.Context(), srv.URL+"/acme", "pat", "Shop/app", 7)
		srv.Close()
		if err != nil || pr.HeadRepo != want || !pr.Draft {
			t.Errorf("fork %q: pr = %+v, err = %v, want head repo %q", fork, pr, err, want)
		}
	}
}

func TestPullRequestComments(t *testing.T) {
	const threads = "/acme/Shop/_apis/git/repositories/app/pullRequests/7/threads"
	var created commentThread
	var patched string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET " + threads:
			_, _ = io.WriteString(w, `{"value":[{"id":1,"isDeleted":true,"comments":[{"id":1,"content":"gone"}]},{"id":2,"comments":[]},{"id":3,"comments":[{"id":5,"content":"hello"},{"id":6,"content":"reply"}]}]}`)
		case "POST " + threads:
			_ = json.NewDecoder(r.Body).Decode(&created)
			_, _ = io.WriteString(w, `{"id":9}`)
		case "GET " + threads + "/3":
			_, _ = io.WriteString(w, `{"id":3,"comments":[{"id":5,"content":"hello"}]}`)
		case "GET " + threads + "/4":
			_, _ = io.WriteString(w, `{"id":4,"comments":[{"id":1,"isDeleted":true}]}`)
		case "PATCH " + threads + "/3/comments/5":
			raw, _ := io.ReadAll(r.Body)
			patched = string(raw)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c, base, ctx := &Client{HTTP: srv.Client()}, srv.URL+"/acme", t.Context()

	got, err := c.ListPullRequestComments(ctx, base, "pat", "Shop/app", 7)
	if err != nil || !slices.Equal(got, []gitprovider.Comment{{ID: 3, Body: "hello"}}) {
		t.Fatalf("list = %+v, %v", got, err)
	}
	id, err := c.CreatePullRequestComment(ctx, base, "pat", "Shop/app", 7, "body")
	if err != nil || id != 9 || created.Status != "closed" || len(created.Comments) != 1 || created.Comments[0].Content != "body" {
		t.Fatalf("create = %d, %v, sent %+v", id, err, created)
	}
	if err := c.UpdatePullRequestComment(ctx, base, "pat", "Shop/app", 7, 3, "new"); err != nil || patched != `{"content":"new"}` {
		t.Fatalf("update = %v, sent %s", err, patched)
	}
	if err := c.UpdatePullRequestComment(ctx, base, "pat", "Shop/app", 7, 4, "new"); !gitprovider.IsNotFound(err) {
		t.Fatalf("update of a deleted comment = %v, want not found", err)
	}
}

func TestCreateRepoWebhookCoversPullRequests(t *testing.T) {
	const hooks = "/acme/_apis/hooks/subscriptions"
	for _, tc := range []struct {
		name    string
		failAt  int
		deleted []string
		cancel  bool
	}{
		{"replaces the old push hook", 0, []string{hooks + "/old"}, false},
		{"takes back a partial registration", 3, []string{hooks + "/n1", hooks + "/n2"}, false},
		{"takes it back after the request is cancelled", 3, []string{hooks + "/n1", hooks + "/n2"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sent []subscription
			var deleted []string
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodDelete:
					deleted = append(deleted, r.URL.Path)
				case r.Method == http.MethodPost:
					var s subscription
					_ = json.NewDecoder(r.Body).Decode(&s)
					sent = append(sent, s)
					if len(sent) == tc.failAt {
						if tc.cancel {
							cancel()
						}
						http.Error(w, "no", http.StatusForbidden)
						return
					}
					_, _ = io.WriteString(w, `{"id":"n`+strconv.Itoa(len(sent))+`"}`)
				case r.URL.Path == hooks:
					_, _ = io.WriteString(w, `{"value":[{"id":"old","eventType":"git.push","publisherInputs":{"projectId":"p1","repository":"r1"},"consumerInputs":{"url":"https://cp/h"}},{"id":"wide","eventType":"git.push","publisherInputs":{"projectId":"p1"},"consumerInputs":{"url":"https://cp/h"}},{"id":"build","eventType":"build.complete","publisherInputs":{"projectId":"p1","repository":"r1"},"consumerInputs":{"url":"https://cp/h"}}]}`)
				default:
					_, _ = io.WriteString(w, `{"id":"r1","name":"app","project":{"id":"p1","name":"Shop"}}`)
				}
			}))
			defer srv.Close()
			err := (&Client{HTTP: srv.Client()}).CreateRepoWebhook(ctx, srv.URL+"/acme", "pat", "Shop/app", "https://cp/h", "s3")
			if (err != nil) != (tc.failAt > 0) {
				t.Fatalf("err = %v", err)
			}
			if !slices.Equal(deleted, tc.deleted) {
				t.Fatalf("deleted = %v, want %v", deleted, tc.deleted)
			}
			if tc.failAt > 0 {
				return
			}
			if len(sent) != len(repoHooks) {
				t.Fatalf("sent %d subscriptions", len(sent))
			}
			for i, s := range sent {
				if s.EventType != repoHooks[i].event || s.PublisherIn["notificationType"] != repoHooks[i].notification || s.PublisherIn["repository"] != "r1" || s.ConsumerIn["basicAuthPassword"] != "s3" {
					t.Errorf("subscription %d = %+v", i, s)
				}
			}
		})
	}
}
