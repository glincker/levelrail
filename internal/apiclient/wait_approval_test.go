package apiclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestWaitForDeployApproval(t *testing.T) {
	cases := []struct {
		name    string
		status  []string
		window  time.Duration
		want    string
		settled bool
	}{
		{"approved after pending", []string{"pending", "approving", "approved"}, 0, "approved", true},
		{"rejected", []string{"rejected"}, 0, "rejected", true},
		{"window elapses", []string{"pending"}, 20 * time.Millisecond, "pending", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var n atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				i := min(int(n.Add(1))-1, len(tc.status)-1)
				_, _ = w.Write([]byte(`{"id":"apr_1","status":"` + tc.status[i] + `"}`))
			}))
			defer srv.Close()
			a, settled, err := NewClient(srv.URL, "tok").WaitForDeployApproval(context.Background(), "apr_1", WaitOptions{Interval: time.Millisecond, Window: tc.window})
			if err != nil {
				t.Fatal(err)
			}
			if a.Status != tc.want || settled != tc.settled {
				t.Fatalf("got %q settled=%v, want %q settled=%v", a.Status, settled, tc.want, tc.settled)
			}
		})
	}
}
