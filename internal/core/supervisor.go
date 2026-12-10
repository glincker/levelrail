//go:build !windows

package core

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/glincker/levelrail/coreapi/corev1"
	"github.com/glincker/levelrail/internal/version"
)

var errIncompatible = errors.New("engine protocol version not supported")

const shutdownSettle = 500 * time.Millisecond

// Supervisor verifies, starts and watches the optional external engine and installs its client.
type Supervisor struct {
	cfg     Config
	dir     string
	logger  *slog.Logger
	mu      sync.Mutex
	status  Status
	current *Client
	peerBad atomic.Bool
}

// NewSupervisor prepares a supervisor; dataDir holds the private engine directory.
func NewSupervisor(cfg Config, dataDir string, logger *slog.Logger) *Supervisor {
	// ref: b206572dd073
	s := &Supervisor{cfg: cfg, dir: filepath.Join(dataDir, "core"), logger: logger}
	s.set(StateDisabled, "", 0)
	return s
}

// Status returns the current snapshot.
func (s *Supervisor) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.status
	// Counters stay readable during an outage, when refused decisions matter most.
	if s.current != nil {
		out.Services = s.current.OfferedServices()
		out.Usage = s.current.Usage()
	}
	return out
}

func (s *Supervisor) set(st State, ver string, restarts int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st != s.status.State {
		s.status.Since = time.Now()
	}
	s.status.State, s.status.EngineVersion, s.status.Restarts = st, ver, restarts
}

// Run blocks until ctx ends. With no engine configured it returns at once and nothing changes.
func (s *Supervisor) Run(ctx context.Context) {
	if s.cfg.Mode == ModeOff {
		return
	}
	if s.cfg.Path == "" {
		s.set(StateAbsent, "", 0)
		return
	}
	backoff, restarts := s.cfg.BackoffBase, 0
	for ctx.Err() == nil {
		if s.shuttingDown() {
			// No restart, but the live client stays until ctx ends.
			<-ctx.Done()
			break
		}
		began := time.Now()
		err := s.runOnce(ctx, restarts)
		// A shutdown signal can stop the engine a moment before ctx is cancelled.
		select {
		case <-ctx.Done():
		case <-s.cfg.Shutdown:
		case <-time.After(shutdownSettle):
		}
		if ctx.Err() != nil || s.shuttingDown() {
			continue
		}
		s.logFailure(err)
		if time.Since(began) > s.cfg.BackoffMax {
			backoff = s.cfg.BackoffBase
		}
		restarts++
		select {
		case <-ctx.Done():
		case <-s.cfg.Shutdown:
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, s.cfg.BackoffMax)
	}
	s.mu.Lock()
	if s.current != nil {
		s.current.SetUp(false)
	}
	s.mu.Unlock()
}

func (s *Supervisor) shuttingDown() bool {
	select {
	case <-s.cfg.Shutdown:
		return true
	default:
		return false
	}
}

func (s *Supervisor) logFailure(err error) {
	switch {
	case errors.Is(err, ErrBadSignature), errors.Is(err, ErrNoSignature), errors.Is(err, ErrNoKey), errors.Is(err, ErrWritable), errors.Is(err, ErrUnreadable):
		s.set(StateUnverified, "", s.Status().Restarts+1)
		s.logger.Error("decision engine failed verification; not started", slog.String("reason", err.Error()))
	case errors.Is(err, errPeerMismatch):
		s.set(StateVerificationFailed, "", s.Status().Restarts+1)
		s.logger.Error("decision engine socket peer check failed; connection refused")
	case errors.Is(err, errIncompatible):
		s.set(StateIncompatible, s.Status().EngineVersion, s.Status().Restarts+1)
		s.logger.Warn("decision engine version not supported", slog.String("version", s.Status().EngineVersion))
	default:
		s.set(StateRestarting, s.Status().EngineVersion, s.Status().Restarts+1)
		s.logger.Warn("decision engine stopped; restarting")
	}
}

// runOnce runs one engine process from verification to exit.
func (s *Supervisor) runOnce(ctx context.Context, restarts int) error {
	data, err := ReadVerified(s.cfg.Path, s.cfg.Key)
	if err != nil {
		return err
	}
	s.peerBad.Store(false)
	s.set(StateStarting, "", restarts)
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	//nolint:gosec // owner-only directory needs the execute bit
	if err := os.Chmod(s.dir, 0o700); err != nil {
		return err
	}
	// Run a private copy of exactly the bytes that were verified.
	bin := filepath.Join(s.dir, "engine")
	sock, cleanup, err := socketPath(s.dir)
	if err != nil {
		return err
	}
	defer cleanup()
	_ = os.Remove(bin)
	//nolint:gosec // the engine copy must be executable
	if err := os.WriteFile(bin, data, 0o700); err != nil { //nolint:gosec // local path chosen by the operator or test
		return err
	}
	cmd := exec.CommandContext(ctx, bin) //nolint:gosec // runs the verified private copy
	cmd.Env = append([]string{EnvSocket + "=" + sock}, s.cfg.ChildEnv...)
	tail := &tailBuffer{max: 300}
	cmd.Stderr = tail
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	defer func() {
		_ = cmd.Process.Kill()
		<-exited
		_ = os.Remove(sock)
	}()

	conn, err := grpc.NewClient("passthrough:///engine",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			c, err := (&net.Dialer{}).DialContext(ctx, "unix", sock)
			if err != nil {
				return nil, err
			}
			if err := checkPeer(c, uint32(os.Geteuid())); err != nil { //nolint:gosec // uid fits uint32
				s.peerBad.Store(true)
				_ = c.Close()
				return nil, err
			}
			return c, nil
		}),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(s.cfg.MaxMsgBytes), grpc.MaxCallSendMsgSize(s.cfg.MaxMsgBytes)),
	)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	hello, err := s.awaitHello(ctx, conn, exited)
	if err != nil {
		if out := tail.String(); out != "" {
			s.logger.Warn("decision engine output before exit", slog.String("output", out))
		}
		return err
	}
	if !Compatible(hello.GetProtocolMajor(), hello.GetProtocolMinor()) {
		s.set(StateIncompatible, hello.GetEngineVersion(), restarts)
		return errIncompatible
	}
	_ = os.Chmod(sock, 0o600)

	client := NewClient(conn, hello.GetServices(), s.cfg.CallTimeout)
	s.mu.Lock()
	if s.current != nil {
		s.current.SetUp(false)
	}
	s.current = client
	s.status.ProtocolMinor = hello.GetProtocolMinor()
	s.mu.Unlock()
	Set(client.Deciders())
	s.set(StateReady, hello.GetEngineVersion(), restarts)
	s.logger.Info("decision engine ready", slog.String("version", hello.GetEngineVersion()))

	err = s.watch(ctx, conn, exited)
	client.SetUp(false)
	return err
}

func (s *Supervisor) awaitHello(ctx context.Context, conn *grpc.ClientConn, exited <-chan struct{}) (*corev1.HelloResponse, error) {
	deadline := time.Now().Add(s.cfg.StartTimeout)
	cc := corev1.NewCoreServiceClient(conn)
	for {
		if resp, err := s.hello(ctx, cc); err == nil {
			return resp, nil
		}
		if s.peerBad.Load() {
			return nil, errPeerMismatch
		}
		if time.Now().After(deadline) {
			return nil, errors.New("engine did not answer in time")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-exited:
			return nil, errors.New("engine exited during start")
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (s *Supervisor) hello(ctx context.Context, cc corev1.CoreServiceClient) (*corev1.HelloResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, s.cfg.CallTimeout)
	defer cancel()
	return cc.Hello(ctx, &corev1.HelloRequest{ClientVersion: version.Version})
}

// watch health checks until the process exits or enough consecutive checks fail.
func (s *Supervisor) watch(ctx context.Context, conn *grpc.ClientConn, exited <-chan struct{}) error {
	cc := corev1.NewCoreServiceClient(conn)
	tick := time.NewTicker(s.cfg.HealthInterval)
	defer tick.Stop()
	fails := 0
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-exited:
			return errors.New("engine exited")
		case <-tick.C:
			if _, err := s.hello(ctx, cc); err != nil {
				fails++
				if fails >= s.cfg.HealthFailures {
					return errors.New("engine unhealthy")
				}
				continue
			}
			fails = 0
		}
	}
}
