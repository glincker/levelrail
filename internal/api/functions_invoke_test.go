package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/functions"
	"github.com/glincker/levelrail/internal/ingress"
)

func TestMergeColdRecordsFoldsWakeHookIntoReplayedCall(t *testing.T) {
	t0 := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
	recs := []ingress.AccessRecord{
		{Time: t0.Add(3 * time.Second), RequestID: "a", Status: 200, Millis: 20},
		{Time: t0, RequestID: "a", Status: 307, Millis: 3000, Cold: true},
		{Time: t0.Add(time.Minute), RequestID: "b", Status: 200, Millis: 5},
	}
	got := mergeColdRecords(recs)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if !got[0].Cold || got[0].Status != 200 || got[0].Millis != 3020 || !got[0].Time.Equal(t0) {
		t.Errorf("merged = %+v", got[0])
	}
	if got[1].Cold {
		t.Errorf("warm call flagged cold: %+v", got[1])
	}
}

func TestMergeColdRecordsPairsPublicReplayWithOtherID(t *testing.T) {
	t0 := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
	c := netip.MustParseAddr("203.0.113.9")
	recs := []ingress.AccessRecord{
		{Time: t0.Add(3100 * time.Millisecond), RequestID: "r2", Host: "h", Method: "GET", Path: "/f", Status: 200, Millis: 20, Client: c},
		{Time: t0, RequestID: "r1", Host: "h", Method: "GET", Path: "/f", Status: 307, Millis: 3000, Cold: true, Client: c},
		{Time: t0.Add(time.Hour), RequestID: "r3", Host: "h", Method: "GET", Path: "/f", Status: 307, Millis: 900, Cold: true, Client: c},
	}
	got := mergeColdRecords(recs)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2: %+v", len(got), got)
	}
	if !got[0].Cold || got[0].Status != 200 || got[0].Millis != 3020 || !got[0].Time.Equal(t0) {
		t.Errorf("paired = %+v", got[0])
	}
	if !got[1].Cold || got[1].Status != 307 {
		t.Errorf("unreplayed 307 = %+v", got[1])
	}
}

func TestMergeColdRecordsLooseHoldNeverTakesPairedReplay(t *testing.T) {
	t0 := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
	c := netip.MustParseAddr("203.0.113.9")
	recs := []ingress.AccessRecord{
		{Time: t0.Add(time.Second), RequestID: "a", Host: "h", Method: "GET", Path: "/f", Status: 200, Millis: 10, Client: c},
		{Time: t0, RequestID: "a", Host: "h", Method: "GET", Path: "/f", Status: 307, Millis: 900, Cold: true, Client: c},
		{Time: t0, RequestID: "b", Host: "h", Method: "GET", Path: "/f", Status: 307, Millis: 3000, Cold: true, Client: c},
	}
	got := mergeColdRecords(recs)
	if len(got) != 2 || got[0].RequestID != "a" || got[0].Millis != 910 || got[1].RequestID != "b" || got[1].Status != 307 {
		t.Fatalf("got = %+v", got)
	}
}

func TestRunFunctionInvokeColdStoredAndReplayable(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SetFunctionCapture(ctx, "fn", true); err != nil {
		t.Fatal(err)
	}
	var hits int
	var gotAuth, gotBody string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits == 1 {
			w.Header().Set("Location", "/hello")
			w.WriteHeader(http.StatusTemporaryRedirect)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)

	res, err := rt.runFunctionInvoke(ctx, "fn", srv.URL, FunctionInvokeRequest{
		Method: "post", Path: "hello", Body: `{"a":1}`, Headers: map[string]string{"Authorization": "Bearer secret", "X-Test": "1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != 200 || res.Body != "ok" || !res.ColdStart || !res.Stored {
		t.Fatalf("result = %+v", res)
	}
	if gotAuth != "Bearer secret" || gotBody != `{"a":1}` {
		t.Errorf("function saw auth %q body %q", gotAuth, gotBody)
	}
	inputs, _ := rt.functionInputStore()
	in, ok := inputs.Get(res.RequestID)
	if !ok || in.Method != "POST" || in.Path != "/hello" || in.Headers.Get("Authorization") != "" || in.Headers.Get("X-Test") != "1" {
		t.Errorf("stored input = %+v, ok=%v", in, ok)
	}
}

func TestRunFunctionInvokeRejectsOversizedBody(t *testing.T) {
	rt, _ := newTestRouter(t)
	_, lim := rt.functionInputStore()
	_, err := rt.runFunctionInvoke(context.Background(), "fn", "https://example.invalid", FunctionInvokeRequest{Body: strings.Repeat("x", lim.RequestBytes+1)})
	if err == nil {
		t.Fatal("want an error for a body past the cap")
	}
}

func TestInputStoreRedactsAndBounds(t *testing.T) {
	s := functions.NewInputStore(functions.InvokeLimits{InputEntries: 2, InputBodyBytes: 4, InputRetention: time.Hour})
	h := http.Header{"Cookie": {"s=1"}, "X-Ok": {"1"}}
	now := time.Now()
	s.Put("a", functions.Input{Function: "f", Body: "abcdefgh", Headers: h, At: now})
	s.Put("b", functions.Input{Function: "f", At: now})
	s.Put("c", functions.Input{Function: "f", At: now})
	if _, ok := s.Get("a"); ok {
		t.Error("oldest entry should be evicted past the count cap")
	}
	s.Put("d", functions.Input{Function: "g", Body: "abcdefgh", Headers: h, At: now})
	in, ok := s.Get("d")
	if !ok || in.Body != "abcd" || in.Headers.Get("Cookie") != "" || in.Headers.Get("X-Ok") != "1" {
		t.Errorf("stored = %+v ok=%v", in, ok)
	}
}

func TestFunctionRouteTransportDialsLocalIngressOnly(t *testing.T) {
	rt, _ := newTestRouter(t)
	var hits int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	_, port, _ := strings.Cut(strings.TrimPrefix(srv.URL, "https://"), ":")
	client := &http.Client{Transport: rt.functionRouteTransport(), Timeout: 2 * time.Second}
	for _, host := range []string{"169.254.169.254", "app.example.invalid"} {
		resp, err := client.Get("https://" + host + ":" + port + "/")
		if err != nil {
			t.Fatalf("%s: %v", host, err)
		}
		_ = resp.Body.Close()
	}
	if hits != 2 {
		t.Errorf("local ingress hits = %d, want 2", hits)
	}
}

type staticAccess struct{ recs []ingress.AccessRecord }

func (s staticAccess) AppAccess(string, ingress.AccessFilter) []ingress.AccessRecord { return s.recs }

func TestInvocationHistoryCarriesColdAndRealDurationOfInvoke(t *testing.T) {
	rt, _ := newTestRouter(t)
	rt.observeInvoke("fn", "req1", true, 1700)
	rt.access = staticAccess{recs: []ingress.AccessRecord{{Time: time.Now(), RequestID: "req1", Status: 200, Millis: 1}}}
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.SetPathValue("name", "fn")
	w := httptest.NewRecorder()
	rt.handleListFunctionInvocations(w, req)
	var body struct {
		Invocations []FunctionInvocation `json:"invocations"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body.Invocations) != 1 {
		t.Fatalf("body %q err %v", w.Body.String(), err)
	}
	if got := body.Invocations[0]; !got.ColdStart || got.DurationMs != 1700 {
		t.Errorf("history = %+v, want cold at 1700ms", got)
	}
}

func TestFunctionRouteTLSVerifiesOffLoopback(t *testing.T) {
	rt, _ := newTestRouter(t)
	for _, local := range []string{"127.0.0.1", "::1", "localhost"} {
		if !rt.functionRouteTLS(local).InsecureSkipVerify {
			t.Errorf("%s: want the loopback exception", local)
		}
	}
	for _, local := range []string{"203.0.112.7", "host.example.com"} {
		cfg := rt.functionRouteTLS(local)
		if cfg.InsecureSkipVerify || cfg.RootCAs == nil {
			t.Errorf("%s: certificate not verified", local)
		}
	}
}
