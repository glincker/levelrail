package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/kit/netguard"
)

func apiInput(base, password string) CreateInput {
	body := `{"password":"` + password + `"}`
	return CreateInput{
		Monitor: Monitor{Name: "flow", Kind: KindAPI, Interval: time.Minute, Timeout: 2 * time.Second, Enabled: true, Spec: Spec{Steps: []Step{
			{Name: "login", Method: "POST", URL: base + "/login", Capture: []Capture{{Name: "token", From: CaptureJSON, Key: "data.token"}}},
			{Name: "me", URL: base + "/me", JSON: []JSONCheck{{Path: "id"}}},
		}}},
		Steps: []StepValues{{Body: &body}, {Headers: map[string]string{"authorization": "Bearer {{token}}"}}},
	}
}

func TestAPIStepsKeepValuesAndNameTheFailingStep(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "true")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path == "/login" && strings.Contains(string(body), "hunter2"):
			_, _ = w.Write([]byte(`{"data":{"token":"tok-kept"}}`))
		case r.URL.Path == "/me" && r.Header.Get("Authorization") == "Bearer tok-kept":
			_, _ = w.Write([]byte(`{"id":7}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(srv.Close)
	svc := New(Options{Config: testConfig(), Store: &memStore{ResultSink: nopSink{}, mons: map[string]Monitor{}}, Secrets: &memSecrets{vals: map[string]string{}}})
	ctx := context.Background()
	for _, tt := range []struct{ password, reason string }{{"hunter2", ""}, {"wrong", "step 1 login: " + ReasonStatus}} {
		m, err := svc.Create(ctx, apiInput(srv.URL, tt.password))
		if err != nil {
			t.Fatal(err)
		}
		values, err := svc.resolveHeaders(ctx, m)
		if err != nil {
			t.Fatal(err)
		}
		res := svc.checker.Check(ctx, m, values)
		if res.Reason != tt.reason || res.OK != (tt.reason == "") {
			t.Errorf("password %q: ok=%v reason=%q, want %q", tt.password, res.OK, res.Reason, tt.reason)
		}
		shown, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(shown), tt.password) || strings.Contains(res.Reason, "tok-kept") {
			t.Errorf("a secret is visible: %s %s", shown, res.Reason)
		}
	}
}

func TestAPIStepsGuardEveryStepAndKeptValues(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "false")
	ctx := context.Background()
	svc := New(Options{Config: testConfig(), Store: &memStore{ResultSink: nopSink{}, mons: map[string]Monitor{}}, Secrets: &memSecrets{vals: map[string]string{}}})
	in := apiInput("https://example.com", "hunter2")
	in.Monitor.Spec.Steps[1].URL = "http://169.254.169.254/latest"
	if _, err := svc.Create(ctx, in); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "step 2") {
		t.Fatalf("internal address on a later step: %v", err)
	}
	in = apiInput("https://example.com", "hunter2")
	in.Monitor.Spec.Steps[1].URL = "https://{{token}}/me"
	if _, err := svc.Create(ctx, in); !errors.Is(err, ErrInvalid) {
		t.Fatalf("templated host: %v", err)
	}
	m, err := svc.Create(ctx, apiInput("https://example.com", "hunter2"))
	if err != nil {
		t.Fatal(err)
	}
	edit := func(secondURL string) error {
		_, err := svc.Update(ctx, m.ID, func(cur Monitor) (CreateInput, error) {
			next := cur
			next.Spec.Steps = append([]Step(nil), cur.Spec.Steps...)
			next.Spec.Steps[1].URL = secondURL
			return CreateInput{Monitor: next, Steps: make([]StepValues, 2)}, nil
		})
		return err
	}
	if err := edit("https://example.com/other"); err != nil {
		t.Fatalf("same origin edit keeps values: %v", err)
	}
	if err := edit("https://example.org/me"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("kept values must not move origin: %v", err)
	}
}

func TestAPIStepsTimeoutIsPerStepWithinTheInterval(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "true")
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		wait := 300 * time.Millisecond
		if r.URL.Path == "/hang" {
			wait = time.Minute
		}
		select {
		case <-time.After(wait):
		case <-stop:
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(stop) })
	steps := func(paths ...string) (out []Step) {
		for _, p := range paths {
			out = append(out, Step{Name: "s", Method: "GET", URL: srv.URL + p})
		}
		return out
	}
	c := NewChecker(testConfig())
	for _, tt := range []struct {
		name              string
		timeout, interval time.Duration
		steps             []Step
		reason            string
	}{
		{"steps add up past the timeout", 700 * time.Millisecond, time.Minute, steps("/a", "/b", "/c"), ""},
		{"one step is too slow", 700 * time.Millisecond, time.Minute, steps("/a", "/hang"), "step 2 s: " + ReasonTimeout},
		{"the run is longer than the interval", 700 * time.Millisecond, 750 * time.Millisecond, steps("/a", "/b", "/c"), "step 3 s: " + ReasonTimeout},
	} {
		res := c.Check(context.Background(), Monitor{Kind: KindAPI, Timeout: tt.timeout, Interval: tt.interval, Spec: Spec{Steps: tt.steps}}, nil)
		if res.Reason != tt.reason || res.OK != (tt.reason == "") {
			t.Errorf("%s: ok=%v reason=%q, want %q", tt.name, res.OK, res.Reason, tt.reason)
		}
	}
}
