package cloudflarehub

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestWorkersStopsOnRateLimitedBindings(t *testing.T) {
	var later atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/workers/scripts"):
			_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"a"},{"id":"b"}]}`)
		case strings.HasSuffix(r.URL.Path, "/workers/domains"):
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			later.Add(1)
			_, _ = fmt.Fprint(w, `{"success":true,"result":[]}`)
		}
	}))
	defer srv.Close()
	c := NewConsole("tok").WithBase(srv.URL).WithSleep(func(time.Duration) {})
	wc := &WorkersClient{C: c, AccountID: "acc"}
	if _, err := wc.Workers(context.Background(), 10); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err = %v, want ErrRateLimited", err)
	}
	if n := later.Load(); n != 0 {
		t.Fatalf("%d calls after the rate limit, want none", n)
	}
}

func TestPagesListUsesAcceptedPageSize(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("per_page") != "10" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":8000024,"message":"Invalid list options provided."}]}`)
			return
		}
		name := "p1"
		if r.URL.Query().Get("page") == "2" {
			name = "p2"
		}
		_, _ = fmt.Fprint(w, `{"success":true,"result":[{"name":"`+name+`"}],"result_info":{"total_pages":2}}`)
	}))
	defer srv.Close()
	wc := &WorkersClient{C: NewConsole("tok").WithBase(srv.URL), AccountID: "acc"}
	got, err := wc.Pages(context.Background())
	if err != nil {
		t.Fatalf("Pages: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d projects, want 2 across both pages", len(got))
	}
}

func TestValidDeploymentID(t *testing.T) {
	for id, want := range map[string]bool{
		"3f2b8c1e-aaaa-4bbb-8ccc-0123456789ab": true,
		"abc123":                               true,
		"":                                     false,
		"../x":                                 false,
		"not-hex":                              false,
		strings.Repeat("a", 65):                false,
	} {
		if got := ValidDeploymentID(id); got != want {
			t.Errorf("ValidDeploymentID(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestNewerFirstComparesInstants(t *testing.T) {
	if !newerFirst("2026-12-02T00:00:00.5Z", "2026-12-02T00:00:00.25Z") || newerFirst("2026-12-02T01:00:00+02:00", "2026-12-02T00:30:00Z") {
		t.Fatal("timestamps with fractions or offsets ordered by text")
	}
}
