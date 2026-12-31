package deploysmoke

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/meshpath"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/probe"
)

func TestNormalize(t *testing.T) {
	t.Parallel()
	got, err := Normalize([]store.SmokeCheck{{Path: " /health "}, {Path: "/search?q=a", Status: "200,204"}}, 2)
	if err != nil || got[0] != (store.SmokeCheck{Path: "/health", Status: DefaultStatus}) || got[1].Status != "200,204" {
		t.Fatalf("Normalize = %+v, %v", got, err)
	}
	secretmask.Add("smoke-path-test-value")
	for name, checks := range map[string][]store.SmokeCheck{
		"full url":        {{Path: "http://169.254.169.254/latest"}},
		"other host":      {{Path: "//evil.example/x"}},
		"no slash":        {{Path: "health"}},
		"empty":           {{Path: ""}},
		"header break":    {{Path: "/a\r\nHost: b"}},
		"space":           {{Path: "/a b"}},
		"backslash":       {{Path: `/\evil.example`}},
		"fragment":        {{Path: "/a#b"}},
		"bad escape":      {{Path: "/%zz"}},
		"bad status":      {{Path: "/a", Status: "ok"}},
		"listed twice":    {{Path: "/a"}, {Path: "/a"}},
		"over the limit":  {{Path: "/a"}, {Path: "/b"}, {Path: "/c"}},
		"credential path": {{Path: "/hook?token=smoke-path-test-value"}},
	} {
		if out, err := Normalize(checks, 2); err == nil {
			t.Errorf("%s: accepted %+v", name, out)
		}
	}
}

type fakeRuntime struct {
	docker.Runtime
	state *docker.ContainerState
	err   error
}

func (f fakeRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return f.state, f.err
}

// fakeAgent is a runtime whose agent probes on its own host.
type fakeAgent struct {
	fakeRuntime
	probeErr error
}

func (fakeAgent) ProbesOnHost() bool { return true }

func (f fakeAgent) CheckRemote(context.Context, string, probe.Config) error { return f.probeErr }

type fakePaths struct{ path meshpath.Path }

func (f fakePaths) Path(context.Context, string) (meshpath.Path, error) { return f.path, nil }

func appServer(t *testing.T) (*httptest.Server, *docker.ContainerState) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
		case "/away":
			http.Redirect(w, r, "http://169.254.169.254/latest", http.StatusFound)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	// A node clock ahead of the control plane must not make this a replacement.
	return srv, &docker.ContainerState{ID: "c1", Created: time.Now().Add(time.Hour), Running: true, Ports: []docker.PortBinding{{ContainerPort: 3000, HostPort: port}}}
}

func TestRun(t *testing.T) {
	t.Parallel()
	srv, state := appServer(t)
	run := func(rt docker.Runtime, svc store.DesiredService, paths meshpath.Resolver, checks ...store.SmokeCheck) Report {
		r := Runner{Runtime: func(string) (docker.Runtime, error) { return rt, nil }, Paths: paths}
		return r.Run(context.Background(), svc, checks, 2*time.Second, "c1")
	}
	web := store.DesiredService{Name: "web", Image: "web:1", Port: 3000}
	remote := web
	remote.NodeID = "node-2"
	ok := store.SmokeCheck{Path: "/ok", Status: DefaultStatus}
	broken := store.SmokeCheck{Path: "/broken", Status: DefaultStatus}

	if rep := run(fakeRuntime{state: state}, web, nil, ok, store.SmokeCheck{Path: "/away", Status: DefaultStatus}); rep.Status != store.SmokePassed || rep.Results[1].Code != http.StatusFound {
		t.Errorf("answers and an unfollowed redirect = %+v, want passed", rep)
	}
	if rep := run(fakeRuntime{state: state}, web, nil, ok, broken); rep.Status != store.SmokeFailed || !strings.Contains(rep.Message, "1 of 2 smoke checks failed, first /broken") || rep.Results[1].Code != http.StatusInternalServerError {
		t.Errorf("one broken path = %+v, want failed", rep)
	}
	if rep := run(fakeRuntime{state: state}, web, nil, store.SmokeCheck{Path: "/away", Status: "200"}); rep.Status != store.SmokeFailed || strings.Contains(rep.Results[0].Error, "follow_redirects") {
		t.Errorf("redirect that is not expected = %+v, want failed without probe-only hints", rep)
	}

	// Whatever hides the app is a skip, so it can never roll a release back.
	replaced := *state
	replaced.ID, replaced.Created = "c2", time.Now().Add(-time.Hour)
	noPort := web
	noPort.Port = 0
	for name, rep := range map[string]Report{
		"no port":              run(fakeRuntime{state: state}, noPort, nil, broken),
		"no container":         run(fakeRuntime{}, web, nil, broken),
		"stopped container":    run(fakeRuntime{state: &docker.ContainerState{}}, web, nil, broken),
		"inspect failed":       run(fakeRuntime{err: errors.New("agent offline")}, web, nil, broken),
		"replaced container":   run(fakeRuntime{state: &replaced}, web, nil, broken),
		"remote without route": run(fakeRuntime{state: state}, remote, nil, broken),
		"agent lost the skill": run(fakeAgent{fakeRuntime{state: state}, probe.ErrRemoteUnsupported}, remote, nil, broken),
		"agent call failed":    run(fakeAgent{fakeRuntime{state: state}, errors.New("stream closed")}, remote, nil, broken),
	} {
		if rep.Status != store.SmokeSkipped || rep.Message == "" {
			t.Errorf("%s = %+v, want skipped with a reason", name, rep)
		}
	}
	if rep := run(fakeAgent{fakeRuntime{state: state}, &probe.Failure{Kind: probe.FailureStatus, Reason: "returned 500"}}, remote, nil, broken); rep.Status != store.SmokeFailed {
		t.Errorf("agent saw a bad answer = %+v, want failed", rep)
	}

	// Over the mesh a refused connection may be the tunnel, not the app.
	srv.Close()
	mesh := fakePaths{meshpath.Path{Usable: true, Address: "127.0.0.1"}}
	if rep := run(fakeRuntime{state: state}, remote, mesh, ok, broken); rep.Status != store.SmokeSkipped {
		t.Errorf("nothing answered over the mesh = %+v, want skipped", rep)
	}
	if rep := run(fakeRuntime{state: state}, web, nil, ok); rep.Status != store.SmokeFailed {
		t.Errorf("local app refused the connection = %+v, want failed", rep)
	}
}

func TestRunRequiresBodyText(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<h1>Something went wrong</h1>"))
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	state := &docker.ContainerState{ID: "c1", Running: true, Ports: []docker.PortBinding{{ContainerPort: 3000, HostPort: port}}}
	svc := store.DesiredService{Name: "web", Image: "web:1", Port: 3000}
	run := func(rt docker.Runtime, svc store.DesiredService, contains string) Report {
		r := Runner{Runtime: func(string) (docker.Runtime, error) { return rt, nil }}
		return r.Run(context.Background(), svc, []store.SmokeCheck{{Path: "/", Status: "200", Contains: contains}}, 2*time.Second, "c1")
	}
	for contains, want := range map[string]string{"": store.SmokePassed, "went wrong": store.SmokePassed, "Welcome": store.SmokeFailed} {
		if rep := run(fakeRuntime{state: state}, svc, contains); rep.Status != want {
			t.Errorf("contains %q = %+v, want %s", contains, rep, want)
		}
	}
	if rep := run(fakeRuntime{state: state}, svc, "Welcome"); !strings.Contains(rep.Message, `do not contain "Welcome"`) {
		t.Errorf("message = %q, want the missing text named", rep.Message)
	}
	remote := svc
	remote.NodeID = "node-2"
	if rep := run(fakeAgent{fakeRuntime{state: state}, nil}, remote, "Welcome"); rep.Status != store.SmokeSkipped {
		t.Errorf("body text through an agent = %+v, want skipped", rep)
	}
	if _, err := Normalize([]store.SmokeCheck{{Path: "/", Contains: strings.Repeat("a", maxContainsBytes+1)}}, 1); err == nil {
		t.Error("Normalize accepted contains over the limit")
	}
}

func TestRunMasksSecretsInTheReport(t *testing.T) {
	t.Parallel()
	const masked = "smoke-report-test-value"
	secretmask.Add(masked)
	_, state := appServer(t)
	svc := store.DesiredService{Name: "web", Image: "web:1", Port: 3000, NodeID: "node-2"}
	for name, rt := range map[string]docker.Runtime{
		"failed check":  fakeAgent{fakeRuntime{state: state}, &probe.Failure{Kind: probe.FailureStatus, Reason: "redirected to /?t=" + masked}},
		"skipped check": fakeAgent{fakeRuntime{state: state}, errors.New("agent said " + masked)},
		"not asked":     fakeRuntime{err: errors.New("inspect said " + masked)},
	} {
		r := Runner{Runtime: func(string) (docker.Runtime, error) { return rt, nil }}
		rep := r.Run(context.Background(), svc, []store.SmokeCheck{{Path: "/a", Status: "200"}}, 2*time.Second, "c1")
		if rep.Message == "" || strings.Contains(rep.Message, masked) {
			t.Errorf("%s: message = %q, want it masked", name, rep.Message)
		}
		for _, res := range rep.Results {
			if res.Error == "" || strings.Contains(res.Error, masked) {
				t.Errorf("%s: result = %+v, want its error masked", name, res)
			}
		}
	}
}

func TestExcuseUnreachedKeepsFailuresOnceSomethingAnswered(t *testing.T) {
	t.Parallel()
	results := []store.SmokeResult{{Outcome: store.SmokePassed}, {Outcome: store.SmokeFailed}}
	excuseUnreached(results, []probe.FailureKind{"", probe.FailureTimeout})
	if results[1].Outcome != store.SmokeFailed {
		t.Errorf("results = %+v, want the hanging path to stay failed", results)
	}
}
