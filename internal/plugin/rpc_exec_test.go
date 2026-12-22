package plugin

import (
	"context"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

type healthSvc struct {
	pluginpb.UnimplementedPluginServiceServer
}

func (healthSvc) Health(context.Context, *pluginpb.HealthRequest) (*pluginpb.HealthResponse, error) {
	return &pluginpb.HealthResponse{Ok: true}, nil
}

// bridgeDocker plays the in-container bridge: it relays exec stdio to a unix socket.
type bridgeDocker struct {
	*fakeDocker
	sock string
	cmds [][]string
}

func (d *bridgeDocker) ExecWithInput(_ context.Context, _ string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	d.cmds = append(d.cmds, cmd)
	conn, err := (&net.Dialer{}).DialContext(context.Background(), "unix", d.sock)
	if err != nil {
		return nil, err
	}
	go func() { _, _ = io.Copy(conn, stdin); _ = conn.(*net.UnixConn).CloseWrite() }()
	return conn, nil
}

func TestRPCControlNeedsExactValue(t *testing.T) {
	get := func(v string) func(string) (string, bool) {
		return func(k string) (string, bool) { return v, k == EnvRPCControl }
	}
	for _, v := range []string{"", "EXEC", "tcp", "127.0.0.1:1"} {
		if c := ConfigFromEnv("ns", t.TempDir(), get(v)); c.RPCControl != "" {
			t.Fatalf("%q must keep the socket default, got %q", v, c.RPCControl)
		}
	}
	if c := ConfigFromEnv("ns", t.TempDir(), get("exec")); c.RPCControl != RPCControlExec {
		t.Fatal("exec was not honoured")
	}
}

func TestRPCControlDefaultKeepsBindMountedSocket(t *testing.T) {
	h := newHarness(t)
	spec := h.m.containerSpec(hostRecord())
	if len(spec.BindMounts) != 1 || !spec.PluginRunBind || strings.HasPrefix(spec.Env["PLUGIN_SOCKET"], "/tmp") {
		t.Fatalf("default path changed: %+v", spec)
	}
}

func TestRPCControlExecKeepsSocketOffTheHost(t *testing.T) {
	h := newHarness(t)
	h.m.cfg.RPCControl = RPCControlExec
	spec := h.m.containerSpec(hostRecord())
	if len(spec.BindMounts) != 0 || spec.PluginRunBind || len(spec.Ports) != 0 || spec.Env["PLUGIN_SOCKET"] != execSocketPath {
		t.Fatalf("exec mode must use the container tmpfs only: %+v", spec)
	}
}

func TestRPCControlExecFailsClosedWithoutExecCapability(t *testing.T) {
	h := newHarness(t)
	h.m.cfg.RPCControl = RPCControlExec
	rec := hostRecord()
	err := h.m.start(context.Background(), rec, h.m.inst(rec.Name))
	if err == nil || !strings.Contains(err.Error(), "cannot exec") {
		t.Fatalf("err = %v", err)
	}
	if len(h.dk.specs) != 0 {
		t.Fatalf("no container may be created without exec: %d", len(h.dk.specs))
	}
}

func TestRPCControlExecDialsThroughStdioBridge(t *testing.T) {
	h := newHarness(t)
	sock := filepath.Join(t.TempDir(), "p.sock")
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", sock)
	if err != nil {
		t.Skip("unix sockets unavailable")
	}
	s := grpc.NewServer()
	pluginpb.RegisterPluginServiceServer(s, healthSvc{})
	go func() { _ = s.Serve(lis) }()
	t.Cleanup(s.Stop)

	bd := &bridgeDocker{fakeDocker: h.dk, sock: sock}
	h.m.docker = bd
	h.m.cfg.RPCControl = RPCControlExec
	rec := hostRecord()
	id, _ := h.dk.Create(context.Background(), h.m.containerSpec(rec))
	_ = h.dk.Start(context.Background(), id)

	client, closer, err := h.m.execDialer(h.m.containerName(rec.Name))(context.Background(), "", 1<<20, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = closer.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := client.Health(ctx, &pluginpb.HealthRequest{})
	if err != nil || !resp.GetOk() {
		t.Fatalf("health over the bridge: %v", err)
	}
	if got := strings.Join(bd.cmds[0], " "); got != "/plugin rpc-bridge" {
		t.Fatalf("cmd = %q", got)
	}
}

type hungExec struct {
	release chan struct{}
	closed  chan struct{}
}

func (h hungExec) ExecWithInput(context.Context, string, []string, io.Reader) (io.ReadCloser, error) {
	<-h.release
	return closeSignal{h.closed}, nil
}

type closeSignal struct{ closed chan struct{} }

func (closeSignal) Read([]byte) (int, error) { return 0, io.EOF }
func (c closeSignal) Close() error           { close(c.closed); return nil }

func TestStartBridgeGivesUpOnAHungDaemonAndClosesALateSession(t *testing.T) {
	h := hungExec{release: make(chan struct{}), closed: make(chan struct{})}
	_, err := startBridge(context.Background(), h, "id", strings.NewReader(""), 20*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	close(h.release)
	select {
	case <-h.closed:
	case <-time.After(5 * time.Second):
		t.Fatal("late session was not closed")
	}
}
