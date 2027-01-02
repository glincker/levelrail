package docker

import (
	"context"
	"errors"
	"io"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	dockerclient "github.com/moby/moby/client"
)

// ErrLogReadTimeout reports a bounded log read the engine stopped answering.
var ErrLogReadTimeout = errors.New("docker: log read timed out")

const (
	defaultLogReadIdle = 30 * time.Second
	defaultLogReadMax  = 5 * time.Minute
	defaultLogMaxLine  = 1 << 20
)

// EnvLogMaxLine is the longest log line kept, in bytes; the rest of a longer one is dropped.
const EnvLogMaxLine = "APP_LOG_MAX_LINE_BYTES"

func logMaxLine() int {
	if n, err := strconv.Atoi(os.Getenv(EnvLogMaxLine)); err == nil && n > 0 {
		return n
	}
	return defaultLogMaxLine
}

// LogReadLimits bounds non-follow log reads; zero fields take the defaults.
type LogReadLimits struct{ Idle, Max time.Duration }

var logLimitSource atomic.Pointer[func() LogReadLimits]

// SetLogReadLimits installs a live source of log read limits, read on every call.
func SetLogReadLimits(f func() LogReadLimits) {
	// ref: 172197a97606
	if f == nil {
		logLimitSource.Store(nil)
		return
	}
	logLimitSource.Store(&f)
}

func logReadLimits() LogReadLimits {
	var l LogReadLimits
	if f := logLimitSource.Load(); f != nil {
		l = (*f)()
	}
	if l.Idle <= 0 {
		l.Idle = defaultLogReadIdle
	}
	if l.Max <= 0 {
		l.Max = defaultLogReadMax
	}
	return l
}

// logStream is an engine log response whose request is cancelled on timeout, which is the
// only reliable way to unblock a read. The context ends when it is closed or abandoned.
type logStream struct {
	ctx    context.Context
	cancel context.CancelCauseFunc
	stop   context.CancelFunc
	rc     io.ReadCloser
	idle   time.Duration
}

// openLogs opens a log read. A follow has no timers and lives exactly as long as ctx.
func (c *Client) openLogs(ctx context.Context, id string, opts dockerclient.ContainerLogsOptions) (*logStream, error) {
	s := &logStream{stop: func() {}}
	if !opts.Follow {
		l := logReadLimits()
		s.idle = l.Idle
		ctx, s.stop = context.WithTimeoutCause(ctx, l.Max, ErrLogReadTimeout)
	}
	s.ctx, s.cancel = context.WithCancelCause(ctx)
	disarm := s.arm()
	rc, err := c.cli.ContainerLogs(s.ctx, id, opts)
	disarm()
	if err != nil {
		if s.timedOut() {
			err = ErrLogReadTimeout
		}
		s.cancel(nil)
		s.stop()
		return nil, err
	}
	s.rc = rc
	return s, nil
}

func (s *logStream) arm() func() {
	if s.idle <= 0 {
		return func() {}
	}
	t := time.AfterFunc(s.idle, func() { s.cancel(ErrLogReadTimeout) })
	return func() { t.Stop() }
}

// timedOut is true when our own limits ended the read, not the caller.
func (s *logStream) timedOut() bool { return errors.Is(context.Cause(s.ctx), ErrLogReadTimeout) }

// Read arms the idle timer only while waiting on the engine, so a slow consumer is not idleness.
func (s *logStream) Read(p []byte) (int, error) {
	disarm := s.arm()
	n, err := s.rc.Read(p)
	disarm()
	if err != nil && s.timedOut() {
		err = ErrLogReadTimeout
	}
	return n, err
}

func (s *logStream) Close() error {
	s.cancel(nil)
	s.stop()
	return s.rc.Close()
}
