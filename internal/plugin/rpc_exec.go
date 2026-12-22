package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"google.golang.org/grpc"
)

const (
	execSocketPath = "/tmp/plugin.sock"
	execBridgeArg  = "rpc-bridge"
	execBinary     = "/plugin"
)

func (m *Manager) rpcExec() bool { return m.cfg.RPCControl == RPCControlExec }

// execDialer reaches the plugin socket through a `docker exec -i` stdio bridge, so no
// listener or host port exists. A missing exec capability fails every dial.
func (m *Manager) execDialer(container string) dialFunc {
	return func(_ context.Context, _ string, maxSend, maxRecv int) (rpcClient, io.Closer, error) {
		ex, ok := m.docker.(execRunner)
		if !ok {
			return nil, nil, errors.New("plugin rpc control: docker client cannot exec")
		}
		dialer := func(ctx context.Context, _ string) (net.Conn, error) {
			st, err := m.docker.InspectByName(ctx, container)
			if err != nil {
				return nil, fmt.Errorf("inspect plugin: %w", err)
			}
			if st == nil || !st.Running {
				return nil, errors.New("plugin rpc control: container not running")
			}
			pr, pw := io.Pipe()
			rc, err := startBridge(ctx, ex, st.ID, pr, m.cfg.StartTimeout)
			if err != nil {
				_ = pw.Close()
				return nil, err
			}
			return &execConn{r: rc, w: pw}, nil
		}
		return newGRPCClient("passthrough:///plugin", maxSend, maxRecv, grpc.WithContextDialer(dialer))
	}
}

// startBridge bounds only the exec setup: the session outlives the dial context, and a hung
// daemon may ignore cancellation, so a late session is closed instead of waited for.
func startBridge(ctx context.Context, ex execRunner, id string, stdin io.Reader, timeout time.Duration) (io.ReadCloser, error) {
	type result struct {
		rc  io.ReadCloser
		err error
	}
	wait, stop := context.WithTimeout(ctx, timeout)
	defer stop()
	sctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan result, 1)
	go func() {
		rc, err := ex.ExecWithInput(sctx, id, []string{execBinary, execBridgeArg}, stdin)
		done <- result{rc, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			cancel()
			return nil, r.err
		}
		return cancelOnClose{r.rc, cancel}, nil
	case <-wait.Done():
		cancel()
		go func() {
			if r := <-done; r.err == nil {
				_ = r.rc.Close()
			}
		}()
		return nil, fmt.Errorf("plugin rpc control: exec bridge did not start: %w", wait.Err())
	}
}

// cancelOnClose releases the session context when the session ends.
type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c cancelOnClose) Close() error {
	defer c.cancel()
	return c.ReadCloser.Close()
}

// execConn adapts an exec session (stdout reader, stdin pipe) to a net.Conn.
type execConn struct {
	r    io.ReadCloser
	w    *io.PipeWriter
	once sync.Once
}

type execAddr struct{}

func (execAddr) Network() string { return "docker-exec" }
func (execAddr) String() string  { return "docker-exec" }

func (c *execConn) Read(b []byte) (int, error)  { return c.r.Read(b) }
func (c *execConn) Write(b []byte) (int, error) { return c.w.Write(b) }
func (c *execConn) Close() error {
	c.once.Do(func() { _ = c.w.Close(); _ = c.r.Close() })
	return nil
}
func (c *execConn) LocalAddr() net.Addr              { return execAddr{} }
func (c *execConn) RemoteAddr() net.Addr             { return execAddr{} }
func (c *execConn) SetDeadline(time.Time) error      { return nil }
func (c *execConn) SetReadDeadline(time.Time) error  { return nil }
func (c *execConn) SetWriteDeadline(time.Time) error { return nil }
