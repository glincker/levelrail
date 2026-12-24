package apiclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWaitForDeploy_RetriesAShortOutage(t *testing.T) {
	const running = `{"id":"d1","outcome":"in_progress"}`
	tests := []struct {
		name    string
		codes   []int
		wantErr bool
	}{
		{"gateway errors after a good read are retried", []int{200, 502, 503, 504, 200}, false},
		{"not found after a good read fails", []int{200, 404}, true},
		{"gateway error on the first read fails", []int{502}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			n := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				code := tc.codes[min(n, len(tc.codes)-1)]
				n++
				w.WriteHeader(code)
				switch {
				case code != http.StatusOK:
				case n == len(tc.codes):
					_, _ = w.Write([]byte(`{"id":"d1","outcome":"healthy"}`))
				default:
					_, _ = w.Write([]byte(running))
				}
			}))
			defer srv.Close()

			res, err := NewClient(srv.URL, "t").WaitForDeploy(context.Background(), "web", "d1", WaitOptions{Interval: time.Millisecond, Window: 5 * time.Second})
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if !tc.wantErr && !res.Done {
				t.Error("want a finished deploy")
			}
		})
	}
}
