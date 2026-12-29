package monitor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/kit/netguard"

	"github.com/glincker/levelrail/internal/probemark"
)

// The ingress leaves out of an app's activity only what probemark.Consume accepts.
func TestHTTPCheckIsMarkedAsOwnProbe(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "true")
	var marks []string
	var accepted []bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		marks = append(marks, r.Header.Get(probemark.Header))
		accepted = append(accepted, probemark.Consume(r))
		if r.URL.Path == "/redir" {
			http.Redirect(w, r, "/", http.StatusFound)
		}
	}))
	defer srv.Close()

	m := httpMon(srv.URL + "/redir")
	m.Spec.FollowRedirects = true
	got := NewChecker(testConfig()).Check(context.Background(), m, map[string]string{probemark.Header: "chosen-by-user"})
	if !got.OK {
		t.Fatalf("check failed: %+v", got)
	}
	if len(accepted) != 2 || !accepted[0] || !accepted[1] {
		t.Fatalf("every hop must be a live probe, got %v", accepted)
	}
	if marks[0] == "chosen-by-user" || marks[0] == marks[1] {
		t.Fatalf("marks must be issued per request, got %v", marks)
	}

	replay := httptest.NewRequest(http.MethodGet, srv.URL, nil)
	replay.Header.Set(probemark.Header, marks[0])
	if probemark.Consume(replay) {
		t.Fatal("a seen mark must not work again")
	}
}
