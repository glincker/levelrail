package statuspage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

type fakeSleepHosts map[string][2]bool

func (f fakeSleepHosts) SleepingHost(_ context.Context, host string) (bool, bool) {
	v := f[host]
	return v[0], v[1]
}

func TestHTTPCheckNeverWakesASleepingApp(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	s := &Service{client: srv.Client()}
	s.SetSleep(fakeSleepHosts{u.Hostname(): {true, false}})
	if got := s.httpCheck(context.Background(), srv.URL); got != Operational || hits.Load() != 0 {
		t.Fatalf("asleep: state=%q hits=%d, want operational and no request", got, hits.Load())
	}
	s.SetSleep(fakeSleepHosts{u.Hostname(): {true, true}})
	if got := s.httpCheck(context.Background(), srv.URL); got != Outage {
		t.Fatalf("failed wake: state=%q, want outage", got)
	}
	s.SetSleep(fakeSleepHosts{})
	if got := s.httpCheck(context.Background(), srv.URL); got != Outage || hits.Load() != 1 {
		t.Fatalf("awake: state=%q hits=%d, want a real probe", got, hits.Load())
	}
}
