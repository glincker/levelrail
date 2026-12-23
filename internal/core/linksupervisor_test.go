//go:build !windows

package core_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/coreapi/corev1"
	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/core/fakecore"
)

const (
	envLinkScript = "LR_TEST_LINK_SCRIPT"
	linkStateMax  = 1024
)

type linkHello struct {
	corev1.UnimplementedCoreServiceServer
	version string
}

func (h linkHello) Hello(context.Context, *corev1.HelloRequest) (*corev1.HelloResponse, error) {
	return &corev1.HelloResponse{EngineVersion: h.version, ProtocolMajor: 1, ProtocolMinor: 7, Services: []string{"link"}, Role: api.RoleLink}, nil
}

// serveLinkEngine acts as the link role process. The hostile script sends bad requests after Start
// and reports each answer's code as an event.
func serveLinkEngine(sock, version, script string) {
	lis, err := net.Listen("unix", sock)
	if err != nil {
		os.Exit(2)
	}
	l := fakecore.NewLink()
	srv := grpc.NewServer()
	corev1.RegisterCoreServiceServer(srv, linkHello{version: version})
	corev1.RegisterLinkServiceServer(srv, fakecore.LinkServer{L: l})
	switch script {
	case "hostile":
		go hostileLink(l)
	case "probe":
		go probeCage(l)
	}
	_ = srv.Serve(lis)
}

func hostileLink(l *fakecore.Link) {
	for len(l.Started().Links) == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	soon := time.Now().Add(time.Minute).Unix()
	save := func(n int) *corev1.LinkHostRequest_SaveState {
		return &corev1.LinkHostRequest_SaveState{SaveState: &corev1.LinkSaveState{State: make([]byte, n), ExpectedVersion: 1}}
	}
	deploy := func(link string, expires int64) *corev1.LinkHostRequest_RequestDeploy {
		return &corev1.LinkHostRequest_RequestDeploy{RequestDeploy: &corev1.LinkDeployRequest{LinkId: link, DeployId: "d1", App: "web", GitRef: "main", ExpiresAtUnix: expires}}
	}
	steps := []struct {
		name string
		req  *corev1.LinkHostRequest
	}{
		{"good save", &corev1.LinkHostRequest{RequestId: 10, LinkId: "l1", Body: save(8)}},
		{"repeat", &corev1.LinkHostRequest{RequestId: 10, LinkId: "l1", Body: save(8)}},
		{"big state", &corev1.LinkHostRequest{LinkId: "l1", Body: save(linkStateMax + 1)}},
		{"no link", &corev1.LinkHostRequest{Body: save(8)}},
		{"other link", &corev1.LinkHostRequest{LinkId: "l1", Body: deploy("l2", soon)}},
		{"late", &corev1.LinkHostRequest{LinkId: "l1", Body: deploy("l1", 1)}},
		{"no body", &corev1.LinkHostRequest{LinkId: "l1"}},
		{"untyped", &corev1.LinkHostRequest{LinkId: "l1", Body: &corev1.LinkHostRequest_ReadStatus{ReadStatus: &corev1.LinkReadStatus{}}}},
		{"good deploy", &corev1.LinkHostRequest{LinkId: "l1", Body: deploy("l1", soon)}},
	}
	ctx := context.Background()
	for _, s := range steps {
		rep, err := l.Ask(ctx, s.req)
		got := "ok"
		if err != nil {
			got = "stream"
		} else if rep.GetError() != nil {
			got = rep.GetError().GetCode() + rep.GetError().GetMessage()
		}
		_, _ = l.Ask(ctx, &corev1.LinkHostRequest{LinkId: "l1", Body: &corev1.LinkHostRequest_ReportEvent{ReportEvent: &corev1.LinkEvent{Kind: s.name, Detail: got}}})
	}
}

type testBackend struct {
	mu             sync.Mutex
	starts         int
	saves, deploys int
	events         map[string]string
}

func (b *testBackend) LinkStart(context.Context) (api.LinkStart, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.starts++
	return api.LinkStart{Links: []api.LinkState{{LinkID: "l1", State: []byte("s"), Version: 1, Phase: api.LinkPhaseActive}}}, nil
}

func (b *testBackend) SaveState(_ context.Context, _ string, _ []byte, v int64) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.saves++
	return v + 1, nil
}

func (b *testBackend) ReadStatus(context.Context, string) (api.LinkStatus, error) {
	return api.LinkStatus{}, errors.New("open /private/path")
}

func (b *testBackend) RequestDeploy(context.Context, api.LinkDeploy) (api.LinkDeployResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.deploys++
	return api.LinkDeployResult{Outcome: api.LinkDeployAccepted}, nil
}

func (b *testBackend) ReportEvent(_ context.Context, _ string, e api.LinkEvent) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.events == nil {
		b.events = map[string]string{}
	}
	b.events[e.Kind] = e.Detail
	return nil
}

func (b *testBackend) startCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.starts
}

func (b *testBackend) event(kind string) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	v, ok := b.events[kind]
	return v, ok
}

func startLink(t *testing.T, cfg core.Config, path string) *core.LinkSupervisor {
	t.Helper()
	cfg.CallTimeout = 2 * time.Second
	lc := core.LinkConfig{Engine: cfg, Enabled: true, CallTimeout: 2 * time.Second, StateMaxBytes: linkStateMax, MaxInflight: 4}
	s := core.NewLinkSupervisor(lc, shortDir(t), slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.RunUncaged()
	runLink(t, s, path)
	return s
}

func runLink(t *testing.T, s *core.LinkSupervisor, path string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx, path); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func waitLink(t *testing.T, s *core.LinkSupervisor, want core.State) {
	t.Helper()
	waitFor(t, "link state "+string(want), func() bool { return s.Status().State == want })
}

func wantUnavailable(t *testing.T, s *core.LinkSupervisor) {
	t.Helper()
	var le *api.LinkError
	if c, err := s.Core(); c != nil || !errors.As(err, &le) || le.Code != api.LinkCodeUnavailable {
		t.Fatalf("link role must be unavailable, got %v %v", c, err)
	}
}

func linkEngine(t *testing.T, version, script string) (string, core.Config) {
	t.Helper()
	key := newKey(t)
	path := signedEngine(t, key)
	cfg := testConfig(path, key, envLinkScript+"="+script)
	cfg.ChildEnv = append(cfg.ChildEnv, envVersion+"="+version)
	return path, cfg
}

func TestLinkRoleRunsOnlyWhileWanted(t *testing.T) {
	path, cfg := linkEngine(t, core.MinLinkEngineVersion, "good")
	s := startLink(t, cfg, path)
	waitLink(t, s, core.StateIdle)
	wantUnavailable(t, s)
	b := &testBackend{}
	s.SetBackend(b)
	s.SetNeeded(true)
	waitLink(t, s, core.StateReady)
	c, err := s.Core()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	inv, err := c.CreateInvitation(ctx, api.LinkInviteRequest{LinkID: "l2", TTLSecs: 60})
	if err != nil || inv.Invitation == "" {
		t.Fatalf("invite %+v %v", inv, err)
	}
	if st, err := c.QueryStatus(ctx, "l1"); err != nil || len(st.Apps) != 1 {
		t.Fatalf("status %+v %v", st, err)
	}
	var le *api.LinkError
	if _, err := c.QueryStatus(ctx, "l2"); !errors.As(err, &le) || le.Code != api.LinkCodeRefused {
		t.Fatalf("pending link answered: %v", err)
	}
	if core.Get().Source != api.SourceBuiltin {
		t.Fatal("the link role must not install deciders")
	}
	s.SetEnabled(false)
	waitLink(t, s, core.StateDisabled)
	wantUnavailable(t, s)
	waitFor(t, "old client to fail", func() bool { _, err := c.QueryStatus(ctx, "l1"); return err != nil })
	s.SetEnabled(true)
	waitLink(t, s, core.StateReady)
	if n := b.startCount(); n != 2 {
		t.Fatalf("each process needs its own start, got %d", n)
	}
	// Off and on again before the supervisor can look must still replace the process.
	if c, err = s.Core(); err != nil {
		t.Fatal(err)
	}
	s.SetEnabled(false)
	s.SetEnabled(true)
	waitFor(t, "a new process", func() bool { return b.startCount() == 3 && s.Status().State == core.StateReady })
	if _, err := c.QueryStatus(ctx, "l1"); err == nil {
		t.Fatal("the old process survived a quick off and on")
	}
	if n := s.Status().Restarts; n != 0 {
		t.Fatalf("a wanted restart was counted as %d crashes", n)
	}
}

func TestLinkRoleNeedsIsolation(t *testing.T) {
	path, cfg := linkEngine(t, core.MinLinkEngineVersion, "good")
	s := core.NewLinkSupervisor(core.LinkConfig{Engine: cfg, Enabled: true, CallTimeout: time.Second, User: "no-such-link-user", MemoryMaxBytes: 512 << 20},
		shortDir(t), slog.New(slog.NewTextHandler(io.Discard, nil)))
	runLink(t, s, path)
	b := &testBackend{}
	s.SetBackend(b)
	s.SetNeeded(true)
	waitLink(t, s, core.StateNotIsolated)
	wantUnavailable(t, s)
	if b.startCount() != 0 {
		t.Fatal("link state was read without isolation")
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestLinkRoleStaysOffWhenBlocked(t *testing.T) {
	path, cfg := linkEngine(t, core.MinLinkEngineVersion, "good")
	var logs syncBuffer
	s := core.NewLinkSupervisor(core.LinkConfig{Engine: cfg, Enabled: true, CallTimeout: time.Second, Blocked: "admin endpoint is open"},
		shortDir(t), slog.New(slog.NewTextHandler(&logs, nil)))
	runLink(t, s, path)
	b := &testBackend{}
	s.SetBackend(b)
	s.SetNeeded(true)
	waitLink(t, s, core.StateNotIsolated)
	waitFor(t, "the reason in the log", func() bool { return strings.Contains(logs.String(), "admin endpoint is open") })
	if b.startCount() != 0 {
		t.Fatal("link state was read while linking is blocked")
	}
}

func TestLinkRoleRefusesUnfitEngines(t *testing.T) {
	good := core.MinLinkEngineVersion
	cases := []struct {
		name, version, script string
		badSig                bool
		want                  core.State
	}{
		{"old version", "0.3.9", "good", false, core.StateUpdateNeeded},
		{"pre-release of the minimum", good + "-rc.1", "good", false, core.StateUpdateNeeded},
		{"engine without the role", good, "", false, core.StateUpdateNeeded},
		{"bad signature", good, "good", true, core.StateUnverified},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path, cfg := linkEngine(t, tc.version, tc.script)
			if tc.badSig {
				cfg.Key = &newKey(t).PublicKey
			}
			s := startLink(t, cfg, path)
			b := &testBackend{}
			s.SetBackend(b)
			s.SetNeeded(true)
			waitLink(t, s, tc.want)
			wantUnavailable(t, s)
			b.mu.Lock()
			defer b.mu.Unlock()
			if b.starts != 0 {
				t.Fatal("link state was read for an engine that must not get it")
			}
		})
	}
}

func TestLinkRoleHostileRequests(t *testing.T) {
	path, cfg := linkEngine(t, core.MinLinkEngineVersion, "hostile")
	s := startLink(t, cfg, path)
	b := &testBackend{}
	s.SetBackend(b)
	s.SetNeeded(true)
	waitFor(t, "the script to finish", func() bool { _, ok := b.event("good deploy"); return ok })
	want := map[string]string{
		"good save": "ok", "repeat": api.LinkCodeDuplicate, "big state": api.LinkCodeTooLarge, "no link": api.LinkCodeInvalid,
		"other link": api.LinkCodeInvalid, "late": api.LinkCodeExpired, "no body": api.LinkCodeInvalid,
		"untyped": api.LinkCodeInternal, "good deploy": "ok",
	}
	for k, v := range want {
		if got, _ := b.event(k); got != v {
			t.Errorf("%s: got %q want %q", k, got, v)
		}
	}
	if b.saves != 1 || b.deploys != 1 {
		t.Errorf("host ran %d saves and %d deploys, want one each", b.saves, b.deploys)
	}
}

func TestLinkRoleWithoutEngineOrRole(t *testing.T) {
	s := startLink(t, core.Config{Mode: core.ModeAuto, BackoffBase: time.Second, BackoffMax: time.Second}, "")
	s.SetBackend(&testBackend{})
	s.SetNeeded(true)
	waitLink(t, s, core.StateAbsent)
	wantUnavailable(t, s)
	var none *core.LinkSupervisor
	none.SetNeeded(true)
	wantUnavailable(t, none)
	if none.Status().Available() {
		t.Fatal("a missing role must not be available")
	}
}

func TestLinkRoleCannotStopDeciders(t *testing.T) {
	path, cfg := linkEngine(t, core.MinLinkEngineVersion, "good")
	dec := startSupervisor(t, cfg)
	waitState(t, dec, core.StateReady)
	s := startLink(t, cfg, path)
	s.SetBackend(&testBackend{})
	s.SetNeeded(true)
	waitLink(t, s, core.StateReady)
	s.SetNeeded(false)
	waitLink(t, s, core.StateIdle)
	if _, err := core.Get().Placement.Spread(context.Background(), api.PlaceRequest{}); err != nil || dec.Status().Restarts != 0 {
		t.Fatalf("decider was disturbed: %v %+v", err, dec.Status())
	}
}

func TestLoadLinkConfigIsOffByDefault(t *testing.T) {
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	c := core.LoadLinkConfig(get, core.LoadConfig(get))
	if c.Enabled || c.StateMaxBytes != 64<<10 || c.Engine.MaxMsgBytes != 1<<20 || c.Engine.StartTimeout != 5*time.Second {
		t.Fatalf("%+v", c)
	}
	env[core.EnvLinkMode] = "On"
	if !core.LoadLinkConfig(get, core.LoadConfig(get)).Enabled {
		t.Fatal("on must enable")
	}
	env[core.EnvMode] = "off"
	if core.LoadLinkConfig(get, core.LoadConfig(get)).Enabled {
		t.Fatal("an engine that is off cannot link")
	}
}
