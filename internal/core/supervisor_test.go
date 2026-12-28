//go:build !windows

package core_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/coreapi/corev1"
	"github.com/glincker/levelrail/coreapi/wire"
	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/core/fakecore"
	"github.com/glincker/levelrail/internal/testutil/leakcheck"
)

const (
	envFake    = "LR_TEST_FAKE_ENGINE"
	envVersion = "LR_TEST_ENGINE_VERSION"
	envProto   = "LR_TEST_ENGINE_PROTOCOL"
	envCrash   = "LR_TEST_ENGINE_CRASH_MARKER"
	envSlow    = "LR_TEST_ENGINE_SLOW"
)

// TestMain lets the test binary act as the engine child process.
func TestMain(m *testing.M) {
	core.RunLinkChild(os.Args[1:])
	if os.Getenv(envFake) != "" && os.Getenv(core.EnvRole) == api.RoleLink && os.Getenv(envLinkScript) != "" {
		serveLinkEngine(os.Getenv(core.EnvSocket), os.Getenv(envVersion), os.Getenv(envLinkScript))
		return
	}
	if os.Getenv(envFake) != "" {
		serveEngine(os.Getenv(core.EnvSocket), os.Getenv(envVersion), os.Getenv(envCrash), os.Getenv(envSlow) != "")
		return
	}
	os.Exit(m.Run())
}

type fakeServer struct {
	corev1.UnimplementedCoreServiceServer
	corev1.UnimplementedDiagnosisServiceServer
	corev1.UnimplementedPlacementServiceServer
	corev1.UnimplementedFailoverServiceServer
	corev1.UnimplementedMeshServiceServer
	corev1.UnimplementedMobileServiceServer
	corev1.UnimplementedTrustServiceServer
	version string
	major   int32
	slow    bool
	d       api.Deciders
	crash   func()
}

func (f *fakeServer) Hello(context.Context, *corev1.HelloRequest) (*corev1.HelloResponse, error) {
	if f.crash != nil {
		f.crash()
	}
	return &corev1.HelloResponse{EngineVersion: f.version, ProtocolMajor: f.major, ProtocolMinor: 0, Services: []string{"placement", "failover", "mesh", "diagnosis", "mobile", "trust"}}, nil
}

func (f *fakeServer) Diagnose(ctx context.Context, in *corev1.DiagnoseInput) (*corev1.Diagnosis, error) {
	if f.slow {
		time.Sleep(500 * time.Millisecond)
	}
	d, _ := f.d.Diagnosis.Diagnose(ctx, wire.FromDiagnoseInput(in))
	return wire.ToDiagnosis(d), nil
}

func (f *fakeServer) Spread(ctx context.Context, in *corev1.PlaceRequest) (*corev1.Pick, error) {
	if f.slow {
		time.Sleep(500 * time.Millisecond)
	}
	p, err := f.d.Placement.Spread(ctx, wire.FromPlaceRequest(in))
	return wire.ToPick(p), err
}

func (f *fakeServer) Decide(ctx context.Context, in *corev1.EnrollFacts) (*corev1.TrustVerdict, error) {
	v, err := f.d.Trust.Decide(ctx, wire.FromEnrollFacts(in))
	return wire.ToTrustVerdict(v), err
}

func (f *fakeServer) DecidePairing(ctx context.Context, in *corev1.PairRequest) (*corev1.PairDecision, error) {
	v, err := f.d.Mobile.DecidePairing(ctx, wire.FromPairRequest(in))
	return wire.ToPairDecision(v), err
}

func (f *fakeServer) PlanEvacuation(ctx context.Context, in *corev1.EvacRequest) (*corev1.EvacPlan, error) {
	v, err := f.d.Failover.PlanEvacuation(ctx, wire.FromEvacRequest(in))
	return wire.ToEvacPlan(v), err
}

func (f *fakeServer) JudgeNode(ctx context.Context, in *corev1.NodeFacts) (*corev1.NodeVerdict, error) {
	v, err := f.d.Failover.JudgeNode(ctx, wire.FromNodeFacts(in))
	return wire.ToNodeVerdict(v), err
}

func protoMajor() int32 {
	if v, err := strconv.Atoi(os.Getenv(envProto)); err == nil {
		return int32(v) //nolint:gosec // small test value
	}
	return 1
}

// serveEngine runs the fake engine; with a crash marker the first run exits shortly after start.
func serveEngine(sock, version, crashMarker string, slow bool) {
	lis, err := net.Listen("unix", sock)
	if err != nil {
		os.Exit(2)
	}
	srv := grpc.NewServer()
	fs := &fakeServer{version: version, major: protoMajor(), slow: slow, d: fakecore.New()}
	corev1.RegisterCoreServiceServer(srv, fs)
	corev1.RegisterDiagnosisServiceServer(srv, fs)
	corev1.RegisterPlacementServiceServer(srv, fs)
	corev1.RegisterFailoverServiceServer(srv, fs)
	corev1.RegisterMobileServiceServer(srv, fs)
	corev1.RegisterTrustServiceServer(srv, fs)
	//nolint:gosec // test marker path
	if _, err := os.Stat(crashMarker); crashMarker != "" && err != nil { //nolint:gosec // local path chosen by the operator or test
		_ = os.WriteFile(crashMarker, nil, 0o600) //nolint:gosec // local path chosen by the operator or test
		var once sync.Once
		// Die shortly after the first answered Hello so the supervisor has seen the engine ready.
		fs.crash = func() { once.Do(func() { go func() { time.Sleep(500 * time.Millisecond); os.Exit(3) }() }) }
	}
	_ = srv.Serve(lis)
}

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// signedEngine copies the test binary to a temp dir and signs it with key.
func signedEngine(t *testing.T, key *ecdsa.PrivateKey) string {
	t.Helper()
	src, err := os.Open(os.Args[0]) //nolint:gosec // local path chosen by the operator or test
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()
	path := filepath.Join(t.TempDir(), "engine")
	dst, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o755) //nolint:gosec // local path chosen by the operator or test
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		t.Fatal(err)
	}
	_ = dst.Close()
	data, _ := os.ReadFile(path) //nolint:gosec // local path chosen by the operator or test
	sum := sha256.Sum256(data)
	sig, err := ecdsa.SignASN1(rand.Reader, key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".sig", []byte(base64.StdEncoding.EncodeToString(sig)), 0o600); err != nil { //nolint:gosec // local path chosen by the operator or test
		t.Fatal(err)
	}
	return path
}

func testConfig(path string, key *ecdsa.PrivateKey, env ...string) core.Config {
	return core.Config{
		Mode: core.ModeAuto, Path: path, Key: &key.PublicKey,
		StartTimeout: 5 * time.Second, CallTimeout: 150 * time.Millisecond,
		BackoffBase: 50 * time.Millisecond, BackoffMax: 200 * time.Millisecond,
		HealthInterval: 100 * time.Millisecond, HealthFailures: 2, MaxMsgBytes: 1 << 20,
		ChildEnv: append([]string{envFake + "=1", envVersion + "=1.0.0"}, env...),
	}
}

func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "lrc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
}

func startSupervisor(t *testing.T, cfg core.Config) *core.Supervisor {
	t.Helper()
	t.Cleanup(core.Reset)
	sup := core.NewSupervisor(cfg, shortDir(t), slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { sup.Run(ctx); close(done) }()
	stop := func() { cancel(); <-done }
	t.Cleanup(stop)
	return sup
}

func waitState(t *testing.T, sup *core.Supervisor, want core.State) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if sup.Status().State == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("state %q, want %q", sup.Status().State, want)
}

func TestSupervisorStartsVerifiedEngine(t *testing.T) {
	key := newKey(t)
	sup := startSupervisor(t, testConfig(signedEngine(t, key), key))
	waitState(t, sup, core.StateReady)
	d := core.Get()
	if d.Source != api.SourceExternal {
		t.Fatalf("source %q", d.Source)
	}
	got, err := d.Diagnosis.Diagnose(context.Background(), api.DiagnoseInput{})
	if err != nil || got.Explanation != "fake diagnosis" {
		t.Fatalf("diagnose %+v %v", got, err)
	}
}

func TestSupervisorRefusesBadSignature(t *testing.T) {
	key := newKey(t)
	path := signedEngine(t, key)
	sup := startSupervisor(t, testConfig(path, newKey(t)))
	waitState(t, sup, core.StateUnverified)
	if core.Get().Source != api.SourceBuiltin {
		t.Fatal("builtin deciders must stay installed")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "core")); err == nil { //nolint:gosec // local path chosen by the operator or test
		t.Fatal("engine must not be started")
	}
}

func TestSupervisorRefusesMissingSignature(t *testing.T) {
	key := newKey(t)
	path := signedEngine(t, key)
	_ = os.Remove(path + ".sig")
	sup := startSupervisor(t, testConfig(path, key))
	waitState(t, sup, core.StateUnverified)
}

func TestSupervisorVersionMismatch(t *testing.T) {
	key := newKey(t)
	cfg := testConfig(signedEngine(t, key), key)
	cfg.ChildEnv = append(cfg.ChildEnv, envProto+"=2")
	sup := startSupervisor(t, cfg)
	waitState(t, sup, core.StateIncompatible)
	if core.Get().Source != api.SourceBuiltin {
		t.Fatal("builtin deciders must stay installed")
	}
}

func TestSupervisorRestartsAfterCrashAndFreezes(t *testing.T) {
	key := newKey(t)
	marker := filepath.Join(shortDir(t), "crashed")
	sup := startSupervisor(t, testConfig(signedEngine(t, key), key, envCrash+"="+marker))
	waitState(t, sup, core.StateReady)
	ctx := context.Background()
	// The first process dies; the installed client must freeze rather than fall back.
	deadline := time.Now().Add(5 * time.Second)
	frozen := false
	for time.Now().Before(deadline) {
		if _, err := core.Get().Placement.Spread(ctx, api.PlaceRequest{}); err != nil {
			frozen = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !frozen {
		t.Fatal("placement never froze after the crash")
	}
	v, _ := core.Get().Trust.Decide(ctx, api.EnrollFacts{Kind: "node"})
	if v.Outcome == api.TrustAccept {
		t.Fatalf("trust must fail closed, got %+v", v)
	}
	// The supervisor restarts the engine and decisions resume.
	deadline = time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if sup.Status().State == core.StateReady && sup.Status().Restarts >= 1 {
			if v, _ := core.Get().Trust.Decide(ctx, api.EnrollFacts{Kind: "node"}); v.Outcome == api.TrustAccept {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("engine did not come back: %+v", sup.Status())
}

func TestClientTimeoutFreezesAndFallsBack(t *testing.T) {
	key := newKey(t)
	sup := startSupervisor(t, testConfig(signedEngine(t, key), key, envSlow+"=1"))
	waitState(t, sup, core.StateReady)
	ctx := context.Background()
	if _, err := core.Get().Placement.Spread(ctx, api.PlaceRequest{}); err == nil {
		t.Fatal("slow placement call must time out")
	}
	// Diagnosis falls back to the built-in rules instead of waiting.
	got, err := core.Get().Diagnosis.Diagnose(ctx, api.DiagnoseInput{})
	if err != nil || got.Explanation == "fake diagnosis" {
		t.Fatalf("expected built-in diagnosis, got %+v %v", got, err)
	}
}

func TestSupervisorQuietWhenEngineExitsDuringShutdown(t *testing.T) {
	leakcheck.Check(t)
	key := newKey(t)
	t.Cleanup(core.Reset)
	var logs bytes.Buffer
	marker := filepath.Join(shortDir(t), "crashed")
	cfg := testConfig(signedEngine(t, key), key, envCrash+"="+marker)
	sup := core.NewSupervisor(cfg, shortDir(t), slog.New(slog.NewTextHandler(&logs, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { sup.Run(ctx); close(done) }()
	waitState(t, sup, core.StateReady)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := core.Get().Placement.Spread(ctx, api.PlaceRequest{}); err != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if strings.Contains(logs.String(), "stopped; restarting") {
		t.Fatalf("shutdown reported as a crash: %s", logs.String())
	}
}

func TestSupervisorNoRestartAfterShutdownSignal(t *testing.T) {
	leakcheck.Check(t)
	key := newKey(t)
	t.Cleanup(core.Reset)
	var logs bytes.Buffer
	marker := filepath.Join(shortDir(t), "crashed")
	cfg := testConfig(signedEngine(t, key), key, envCrash+"="+marker)
	signalled := make(chan struct{})
	cfg.Shutdown = signalled
	sup := core.NewSupervisor(cfg, shortDir(t), slog.New(slog.NewTextHandler(&logs, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { sup.Run(ctx); close(done) }()
	waitState(t, sup, core.StateReady)
	close(signalled)
	// Longer than the settle and backoff: the context is still live, as while draining.
	select {
	case <-done:
		t.Fatal("supervisor returned before its context ended")
	case <-time.After(1500 * time.Millisecond):
	}
	cancel()
	<-done
	if strings.Contains(logs.String(), "stopped; restarting") {
		t.Fatalf("shutdown reported as a crash: %s", logs.String())
	}
}

func TestSupervisorDoesNothingWithoutEngine(t *testing.T) {
	sup := core.NewSupervisor(core.LoadConfig(func(string) string { return "" }), t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	sup.Run(context.Background())
	if core.Get().Source != api.SourceBuiltin {
		t.Fatal("builtin deciders must stay installed")
	}
}

func TestLoadConfigDefaultsAndOff(t *testing.T) {
	c := core.LoadConfig(func(k string) string {
		return map[string]string{core.EnvMode: "off", core.EnvCallTimeout: "bad"}[k]
	})
	if c.Mode != core.ModeOff || c.CallTimeout != 2*time.Second || c.MaxMsgBytes != 4<<20 || c.StartTimeout != 5*time.Second {
		t.Fatalf("%+v", c)
	}
}

func TestEmbeddedKeyIsValid(t *testing.T) {
	if core.EmbeddedKey() == nil {
		t.Fatal("embedded key must parse")
	}
}
