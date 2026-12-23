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
	"runtime"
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
	s.set(StateStarting, "", restarts)
	p, err := launchEngine(ctx, s.cfg, s.dir, data)
	if err != nil {
		return err
	}
	defer p.stop()

	hello, err := p.awaitHello(ctx)
	if err != nil {
		if out := p.tail.String(); out != "" {
			s.logger.Warn("decision engine output before exit", slog.String("output", out))
		}
		return err
	}
	if !Compatible(hello.GetProtocolMajor(), hello.GetProtocolMinor()) {
		s.set(StateIncompatible, hello.GetEngineVersion(), restarts)
		return errIncompatible
	}
	_ = os.Chmod(p.sock, 0o600)

	client := NewClient(p.conn, hello.GetServices(), s.cfg.CallTimeout)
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

	err = p.watch(ctx)
	client.SetUp(false)
	return err
}

// engineProc is one running engine child and its private connection, in either role.
type engineProc struct {
	cfg     Config
	cmd     *exec.Cmd
	conn    *grpc.ClientConn
	sock    string
	tail    *tailBuffer
	exited  chan struct{}
	peerBad atomic.Bool
	stop    func()
}

// launchEngine runs a private copy of exactly the verified bytes in dir and connects to it.
func launchEngine(ctx context.Context, cfg Config, dir string, data []byte, extraEnv ...string) (*engineProc, error) {
	bin, err := writeEngine(dir, data, 0o700)
	if err != nil {
		return nil, err
	}
	sock, cleanup, err := socketPath(dir)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin)                                           //nolint:gosec // runs the verified private copy
	return startEngine(cfg, cmd, sock, uint32(os.Geteuid()), cleanup, extraEnv...) //nolint:gosec // uid fits uint32
}

// writeEngine stores the verified bytes in the owner-only dir; mode decides who may execute an open handle.
func writeEngine(dir string, data []byte, mode os.FileMode) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	//nolint:gosec // owner-only directory needs the execute bit
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	bin := filepath.Join(dir, "engine")
	_ = os.Remove(bin)
	if err := os.WriteFile(bin, data, mode); err != nil { //nolint:gosec // local path chosen by the operator or test
		return "", err
	}
	// The umask may have removed bits.
	return bin, os.Chmod(bin, mode)
}

// startEngine runs cmd and connects to sock, accepting only a peer that runs as uid. It owns cleanup, and
// cmd.Cancel must kill everything cmd started.
func startEngine(cfg Config, cmd *exec.Cmd, sock string, uid uint32, cleanup func(), extraEnv ...string) (*engineProc, error) {
	p := &engineProc{cfg: cfg, cmd: cmd, sock: sock, tail: &tailBuffer{max: 300}, exited: make(chan struct{})}
	cmd.Env = append(append([]string{EnvSocket + "=" + sock}, extraEnv...), cfg.ChildEnv...)
	cmd.Stderr = p.tail
	if cmd.WaitDelay = cfg.StopGrace; cmd.WaitDelay <= 0 {
		cmd.WaitDelay = defaultStopGrace
	}
	started := make(chan error, 1)
	go func() {
		// A parent-death signal follows the starting thread, so that thread must outlive the child.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		err := cmd.Start()
		started <- err
		if err == nil {
			_ = cmd.Wait()
			close(p.exited)
		}
	}()
	if err := <-started; err != nil {
		cleanup()
		return nil, err
	}
	p.stop = func() {
		if p.conn != nil {
			_ = p.conn.Close()
		}
		_ = cmd.Cancel()
		<-p.exited
		_ = os.Remove(sock)
		cleanup()
	}
	var err error
	p.conn, err = grpc.NewClient("passthrough:///engine",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			c, err := (&net.Dialer{}).DialContext(ctx, "unix", sock)
			if err != nil {
				return nil, err
			}
			if err := checkPeer(c, uid); err != nil {
				p.peerBad.Store(true)
				_ = c.Close()
				return nil, err
			}
			return c, nil
		}),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(cfg.MaxMsgBytes), grpc.MaxCallSendMsgSize(cfg.MaxMsgBytes)),
	)
	if err != nil {
		p.stop()
		return nil, err
	}
	return p, nil
}

// exitCode is -1 while the process still runs.
func (p *engineProc) exitCode() int {
	select {
	case <-p.exited:
		return p.cmd.ProcessState.ExitCode()
	default:
		return -1
	}
}

func (p *engineProc) awaitHello(ctx context.Context) (*corev1.HelloResponse, error) {
	deadline := time.Now().Add(p.cfg.StartTimeout)
	for {
		if resp, err := p.hello(ctx); err == nil {
			return resp, nil
		}
		if p.peerBad.Load() {
			return nil, errPeerMismatch
		}
		if time.Now().After(deadline) {
			return nil, errors.New("engine did not answer in time")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-p.exited:
			return nil, errors.New("engine exited during start")
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (p *engineProc) hello(ctx context.Context) (*corev1.HelloResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, p.cfg.CallTimeout)
	defer cancel()
	return corev1.NewCoreServiceClient(p.conn).Hello(ctx, &corev1.HelloRequest{ClientVersion: version.Version})
}

// watch health checks until the process exits or enough consecutive checks fail.
func (p *engineProc) watch(ctx context.Context) error {
	tick := time.NewTicker(p.cfg.HealthInterval)
	defer tick.Stop()
	fails := 0
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-p.exited:
			return errors.New("engine exited")
		case <-tick.C:
			if _, err := p.hello(ctx); err != nil {
				fails++
				if fails >= p.cfg.HealthFailures {
					return errors.New("engine unhealthy")
				}
				continue
			}
			fails = 0
		}
	}
}
