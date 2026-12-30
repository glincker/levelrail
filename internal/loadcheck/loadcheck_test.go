package loadcheck

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func targetFor(srv *httptest.Server) Target {
	return Target{Scheme: "http", Domain: "app.example.test", DialAddr: strings.TrimPrefix(srv.URL, "http://")}
}

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		wantReason string
	}{
		{"healthy", http.StatusOK, ReasonCompleted},
		{"failing stops early", http.StatusInternalServerError, ReasonErrors},
		{"redirect is not followed or counted as ok", http.StatusFound, ReasonNotMeasured},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if r.URL.Path != "/" {
					t.Errorf("redirect followed to %s", r.URL.Path)
				}
				w.Header().Set("Location", "http://other.example.test/elsewhere")
				w.WriteHeader(tt.status)
			}))
			defer srv.Close()
			target := targetFor(srv)
			res := Run(context.Background(), NewClient(target), target, Limits{Rate: 20, Concurrency: 1, Duration: time.Second})
			if res.Reason != tt.wantReason {
				t.Fatalf("reason = %s, want %s (%+v)", res.Reason, tt.wantReason, res)
			}
			if tt.wantReason == ReasonNotMeasured &&
				(res.OK != 0 || res.Redirects != res.Sent || !strings.Contains(res.Sentence, "not measured")) {
				t.Fatalf("redirects counted as answers: %+v", res)
			}
			if got := int(hits.Load()); got > 21 {
				t.Fatalf("hits = %d, above the rate cap", got)
			}
		})
	}
}

func TestManagerOneAtATimeAndCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	target := targetFor(srv)
	m := NewManager()
	limits := Limits{Rate: 5, Concurrency: 1, Duration: MaxDuration}
	slot, err := m.Reserve("a")
	if err != nil {
		t.Fatal(err)
	}
	slot.Start("1", "", NewClient(target), target, limits)
	slot.Release()
	if _, err := m.Reserve("b"); !errors.Is(err, ErrBusy) {
		t.Fatalf("second reserve err = %v, want ErrBusy", err)
	}
	if m.Cancel("b") || !m.Cancel("a") {
		t.Fatal("only the running app can be cancelled")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		st, _ := m.Get("a")
		if st.State == StateFinished {
			if st.Result.Reason != ReasonCancelled {
				t.Fatalf("reason = %s", st.Result.Reason)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("run did not stop")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRunStopsWhenTheTargetMoves(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	target := targetFor(srv)
	target.Still = func() bool { return false }
	res := Run(context.Background(), NewClient(target), target, Limits{Rate: 20, Concurrency: 1, Duration: MaxDuration})
	if res.Reason != ReasonCancelled || hits.Load() != 0 {
		t.Fatalf("reason = %s, hits = %d", res.Reason, hits.Load())
	}
}

func TestManagerDropForgetsARunningAndAnOldResult(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	target := targetFor(srv)
	m := NewManager()
	slot, err := m.Reserve("a")
	if err != nil {
		t.Fatal(err)
	}
	slot.Start("1", "", NewClient(target), target, Limits{Rate: 5, Concurrency: 1, Duration: MaxDuration})
	m.Drop("a")
	deadline := time.Now().Add(5 * time.Second)
	for {
		next, err := m.Reserve("b")
		if err == nil {
			next.Release()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("dropped run did not stop")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := m.Get("a"); ok {
		t.Fatal("dropped run is still readable")
	}
	m.runs["old"] = Status{State: StateFinished, StartedAt: time.Now().Add(-resultTTL - time.Minute)}
	if _, ok := m.Get("old"); ok {
		t.Fatal("expired result is still readable")
	}
}
