// Package fakedriver is a scriptable in-memory build driver served over a unix
// socket, for exercising the gRPC driver adapter and the conformance suite.
package fakedriver

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"

	"github.com/glincker/levelrail/internal/build/driverpb"
)

// FixedDigest is the digest the default terminal frame reports.
const FixedDigest = "sha256:0000000000000000000000000000000000000000000000000000000000000001"

// Scenario scripts one build. The zero value is a quick successful build.
type Scenario struct {
	// Steps are the events before the terminal frame; empty means SuccessSteps.
	Steps []*driverpb.BuildEvent
	// Terminal replaces the default done frame, for example with a failure.
	Terminal *driverpb.BuildEvent
	// StepDelay waits before each step, so a build can be slow enough to cancel.
	StepDelay time.Duration
	// CancelTeardown is how long stopping the work takes after a Cancel.
	CancelTeardown time.Duration

	// The flags below make the driver break the protocol on purpose.
	OmitTerminal       bool
	DuplicateTerminal  bool
	ExtraAfterTerminal bool
}

// Config describes the fake driver.
type Config struct {
	Name            string
	Version         string
	ProtocolVersion uint32
	Capabilities    *driverpb.Capabilities
	Default         Scenario
	// ByTag overrides Default for builds whose tag matches.
	ByTag map[string]Scenario
}

// Server is the fake driver.
type Server struct {
	driverpb.UnimplementedBuildDriverServer
	cfg Config

	mu       sync.Mutex
	active   map[string]*job
	requests []*driverpb.BuildRequest
	running  atomic.Int32
}

type job struct {
	cancel  chan struct{}
	once    sync.Once
	stopped chan struct{}
}

// New returns a fake driver; call Start to serve it.
func New(cfg Config) *Server {
	if cfg.Name == "" {
		cfg.Name = "fake"
	}
	if cfg.Version == "" {
		cfg.Version = "0.0.1"
	}
	if cfg.ProtocolVersion == 0 {
		cfg.ProtocolVersion = 1
	}
	if cfg.Capabilities == nil {
		cfg.Capabilities = &driverpb.Capabilities{
			StageEvents: true, PerStageCache: true, Cancel: true, Rootless: true,
			Platforms: []string{"linux/amd64"},
			Kinds:     []driverpb.BuildKind{driverpb.BuildKind_BUILD_KIND_DOCKERFILE, driverpb.BuildKind_BUILD_KIND_RAILPACK},
		}
	}
	return &Server{cfg: cfg, active: map[string]*job{}}
}

// Start serves s on a fresh unix socket until the test ends and returns its path.
func (s *Server) Start(tb testing.TB) string {
	tb.Helper()
	dir, err := os.MkdirTemp("", "lrd")
	if err != nil {
		tb.Fatal(err)
	}
	sock := filepath.Join(dir, "d.sock")
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", sock)
	if err != nil {
		tb.Fatal(err)
	}
	g := grpc.NewServer()
	driverpb.RegisterBuildDriverServer(g, s)
	go func() { _ = g.Serve(lis) }()
	tb.Cleanup(func() {
		g.Stop()
		_ = os.RemoveAll(dir)
	})
	return sock
}

// Running reports how many builds still have work in flight.
func (s *Server) Running() int { return int(s.running.Load()) }

// Requests returns the build requests received so far.
func (s *Server) Requests() []*driverpb.BuildRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*driverpb.BuildRequest(nil), s.requests...)
}

// Describe answers the handshake.
func (s *Server) Describe(context.Context, *driverpb.DescribeRequest) (*driverpb.DescribeResponse, error) {
	return &driverpb.DescribeResponse{
		Name: s.cfg.Name, Version: s.cfg.Version,
		ProtocolVersion: s.cfg.ProtocolVersion, Capabilities: s.cfg.Capabilities,
	}, nil
}

func (s *Server) scenario(tag string) Scenario {
	if sc, ok := s.cfg.ByTag[tag]; ok {
		return sc
	}
	return s.cfg.Default
}

// Build plays the scenario for the request's tag.
func (s *Server) Build(req *driverpb.BuildRequest, stream grpc.ServerStreamingServer[driverpb.BuildEvent]) error {
	sc := s.scenario(req.GetTag())
	j := &job{cancel: make(chan struct{}), stopped: make(chan struct{})}
	s.mu.Lock()
	s.active[req.GetBuildId()] = j
	s.requests = append(s.requests, req)
	s.mu.Unlock()
	s.running.Add(1)
	defer func() {
		s.running.Add(-1)
		close(j.stopped)
		s.mu.Lock()
		delete(s.active, req.GetBuildId())
		s.mu.Unlock()
	}()

	send := func(ev *driverpb.BuildEvent) error {
		ev.BuildId = req.GetBuildId()
		return stream.Send(ev)
	}
	steps := sc.Steps
	if len(steps) == 0 {
		steps = SuccessSteps()
	}
	for _, st := range steps {
		if sc.StepDelay > 0 {
			select {
			case <-j.cancel:
				time.Sleep(sc.CancelTeardown)
				return send(FailureFrame(driverpb.FailureCode_FAILURE_CODE_CANCELLED, "cancelled", false))
			case <-stream.Context().Done():
				return stream.Context().Err()
			case <-time.After(sc.StepDelay):
			}
		}
		if err := send(cloneEvent(st)); err != nil {
			return err
		}
	}
	if sc.OmitTerminal {
		return nil
	}
	term := sc.Terminal
	if term == nil {
		term = DoneFrame(req.GetTag())
	}
	if err := send(cloneEvent(term)); err != nil {
		return err
	}
	if sc.DuplicateTerminal {
		return send(cloneEvent(term))
	}
	if sc.ExtraAfterTerminal {
		return send(LogLine("build", "stdout", "late"))
	}
	return nil
}

// Cancel stops the build and returns once its work has ended.
func (s *Server) Cancel(ctx context.Context, req *driverpb.CancelRequest) (*driverpb.CancelResponse, error) {
	s.mu.Lock()
	j := s.active[req.GetBuildId()]
	s.mu.Unlock()
	if j == nil {
		return &driverpb.CancelResponse{State: driverpb.FinalState_FINAL_STATE_NOT_FOUND}, nil
	}
	j.once.Do(func() { close(j.cancel) })
	select {
	case <-j.stopped:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return &driverpb.CancelResponse{State: driverpb.FinalState_FINAL_STATE_CANCELLED}, nil
}

func cloneEvent(e *driverpb.BuildEvent) *driverpb.BuildEvent {
	return &driverpb.BuildEvent{Event: e.Event}
}
