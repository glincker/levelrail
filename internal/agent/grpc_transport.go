// id: e22f720900ab

package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/registrypin"
)

// GRPCTransport is the control-plane side of a reverse-dialed agent connection, built on the agent's session mux.
type GRPCTransport struct {
	mux  *mux
	caps *capSet
	// tunnels and nodeID are set by the server for a live session; nil in tests that do not tunnel.
	tunnels *tunnelHub
	nodeID  string
	fence   FenceHooks
	// images is set by the server; nil means this transport never sends images.
	images *imageDeliverer
}

// capSet holds what an agent advertised in its hello. It is shared with the
// mux hello handler, which runs before the transport is registered.
type capSet struct {
	mu      sync.RWMutex
	set     map[string]bool
	drivers []string
}

// storeDrivers records the build drivers the agent's hello listed.
func (c *capSet) storeDrivers(drivers []string) {
	c.mu.Lock()
	c.drivers = append([]string(nil), drivers...)
	c.mu.Unlock()
}

// buildDrivers returns the advertised drivers, none for an agent without build_driver_v1.
func (c *capSet) buildDrivers() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.set[CapBuildDriverV1] {
		return nil
	}
	return append([]string(nil), c.drivers...)
}

func (c *capSet) store(caps []string) {
	m := make(map[string]bool, len(caps))
	for _, name := range caps {
		m[name] = true
	}
	c.mu.Lock()
	c.set = m
	c.mu.Unlock()
}

// list returns the advertised names, sorted.
func (c *capSet) list() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]string, 0, len(c.set))
	for name := range c.set {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// has fails closed: before the hello arrives nothing is advertised.
func (c *capSet) has(name string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.set[name]
}

func newGRPCTransport(m *mux) *GRPCTransport {
	return newGRPCTransportWithCaps(m, &capSet{})
}

func newGRPCTransportWithCaps(m *mux, caps *capSet) *GRPCTransport {
	t := &GRPCTransport{mux: m, caps: caps}
	if m != nil {
		m.decorate = t.attachImageMirror
	}
	return t
}

var (
	_ Transport                 = (*GRPCTransport)(nil)
	_ docker.TTYRuntime         = (*GRPCTransport)(nil)
	_ docker.ExitStateInspector = (*GRPCTransport)(nil)
	_ docker.StatsInspector     = (*GRPCTransport)(nil)
	_ docker.ExecSession        = (*execTTYStream)(nil)
)

// InspectByName implements Transport (docker.Runtime).
func (t *GRPCTransport) InspectByName(ctx context.Context, name string) (*docker.ContainerState, error) {
	resp, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_InspectByName{InspectByName: &agentpb.InspectByNameRequest{Name: name}},
	})
	if err != nil {
		return nil, err
	}
	got := resp.GetInspectByName()
	if got == nil || !got.GetFound() {
		return nil, nil
	}
	return containerStateFromPB(got.GetState()), nil
}

// InspectExitState implements docker.ExitStateInspector over the wire; an agent too old to know it is treated as can't-tell.
func (t *GRPCTransport) InspectExitState(ctx context.Context, name string) (*docker.ExitState, error) {
	resp, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_InspectExitState{InspectExitState: &agentpb.InspectExitStateRequest{Name: name}},
	})
	if err != nil {
		return nil, err
	}
	got := resp.GetInspectExitState()
	if got == nil || !got.GetFound() {
		return nil, nil
	}
	return exitStateFromPB(got.GetState()), nil
}

// ReportsExitTimes lets run-to-completion treat zero exit times as never started; older agents keep the old rule.
func (t *GRPCTransport) ReportsExitTimes() bool {
	return t.caps.has(CapExitTimes)
}

// Create implements Transport (docker.Runtime).
func (t *GRPCTransport) Create(ctx context.Context, spec docker.ContainerSpec) (string, error) {
	if len(spec.SecretFiles) > 0 {
		// Not carried over the wire, so an agent would start the app without its secrets.
		return "", fmt.Errorf("%w: secret files are only supported on the control plane's own node", ErrAgentLacksCapability)
	}
	if spec.NeedsSecurityCapability() && !t.caps.has(CapContainerSpecSecurity) {
		return "", ErrAgentLacksCapability
	}
	if spec.WorkingDir != "" && !t.caps.has(CapContainerSpecWorkdir) {
		return "", fmt.Errorf("%w: working_dir needs %s", ErrAgentLacksCapability, CapContainerSpecWorkdir)
	}
	if spec.NeedsRuntimeCapability() && !t.caps.has(CapContainerSpecRuntime) {
		return "", fmt.Errorf("%w: runtime options need %s", ErrAgentLacksCapability, CapContainerSpecRuntime)
	}
	if spec.NeedsFilesCapability() && !t.caps.has(CapContainerSpecFiles) {
		return "", ErrAgentLacksCapability
	}
	if spec.RegistryAuth != nil {
		// An image with its own credential is pulled directly.
		ctx = registrypin.WithOverride(ctx, registrypin.Mirror{}, nil)
	}
	if spec.RegistryAuth != nil && spec.RegistryAuth.Bearer != "" && !t.caps.has(CapRegistryBearer) {
		// The older agent would ignore the token, so keep the secret off the wire.
		spec.RegistryAuth = nil
	}
	sourceID, sent, err := t.deliverImage(ctx, spec.Image)
	if err != nil {
		return "", err
	}
	if sent {
		// No registry has this image, so the node must never pull it.
		spec.ForcePull = false
		if sourceID != "" {
			spec.Labels = withSourceImageLabel(spec.Labels, sourceID)
		}
	}
	resp, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_Create{Create: &agentpb.CreateRequest{Spec: containerSpecToPB(spec)}},
	})
	if err != nil {
		return "", err
	}
	return resp.GetCreate().GetId(), nil
}

// Start implements Transport (docker.Runtime).
func (t *GRPCTransport) Start(ctx context.Context, id string) error {
	_, err := t.destructive(ctx, "start", func(tok uint64, tg string) *agentpb.AgentRequest {
		return &agentpb.AgentRequest{Op: &agentpb.AgentRequest_Start{Start: &agentpb.StartRequest{Id: id, FenceToken: tok, FenceTarget: tg}}}
	})
	return err
}

// Stop sends timeout < 0 as TimeoutMs -1, so an indefinite wait is not silently clamped to zero.
func (t *GRPCTransport) Stop(ctx context.Context, id string, timeout time.Duration) error {
	ms := timeout.Milliseconds()
	if timeout < 0 {
		ms = -1
	}
	_, err := t.destructive(ctx, "stop", func(tok uint64, tg string) *agentpb.AgentRequest {
		return &agentpb.AgentRequest{Op: &agentpb.AgentRequest_Stop{Stop: &agentpb.StopRequest{Id: id, TimeoutMs: ms, FenceToken: tok, FenceTarget: tg}}}
	})
	return err
}

// Remove implements Transport (docker.Runtime).
func (t *GRPCTransport) Remove(ctx context.Context, id string, force bool) error {
	return t.remove(ctx, id, force, false)
}

// RemoveWithVolumes implements docker.AnonVolumeRemover. An agent that predates
// the remove_volumes field ignores it and keeps the volumes until it updates.
func (t *GRPCTransport) RemoveWithVolumes(ctx context.Context, id string, force bool) error {
	return t.remove(ctx, id, force, true)
}

func (t *GRPCTransport) remove(ctx context.Context, id string, force, volumes bool) error {
	_, err := t.destructive(ctx, "remove", func(tok uint64, tg string) *agentpb.AgentRequest {
		return &agentpb.AgentRequest{Op: &agentpb.AgentRequest_Remove{Remove: &agentpb.RemoveRequest{Id: id, Force: force, RemoveVolumes: volumes, FenceToken: tok, FenceTarget: tg}}}
	})
	return err
}

// UpdateResources implements Transport (docker.Runtime).
func (t *GRPCTransport) UpdateResources(ctx context.Context, id string, resources docker.Resources) error {
	_, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_UpdateResources{UpdateResources: &agentpb.UpdateResourcesRequest{
			Id:        id,
			Resources: resourcesToPB(&resources),
		}},
	})
	return err
}

// ListImages implements Transport (docker.Runtime).
func (t *GRPCTransport) ListImages(ctx context.Context, repo string) ([]docker.ImageInfo, error) {
	resp, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_ListImages{ListImages: &agentpb.ListImagesRequest{Repo: repo}},
	})
	if err != nil {
		return nil, err
	}
	return imageInfosFromPB(resp.GetListImages().GetImages()), nil
}

// ListByPrefix implements Transport (docker.Runtime).
func (t *GRPCTransport) ListByPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error) {
	resp, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_ListByPrefix{ListByPrefix: &agentpb.ListByPrefixRequest{Prefix: prefix}},
	})
	if err != nil {
		return nil, err
	}
	return containerStatesFromPB(resp.GetListByPrefix().GetContainers()), nil
}

// Stats implements docker.StatsInspector over the wire; an agent too old for it makes the collector skip this target.
func (t *GRPCTransport) Stats(ctx context.Context, containerID string) (docker.ContainerStats, error) {
	resp, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_Stats{Stats: &agentpb.StatsRequest{ContainerId: containerID}},
	})
	if err != nil {
		return docker.ContainerStats{}, err
	}
	return containerStatsFromPB(resp.GetStats().GetStats()), nil
}

// Exec runs its initial round trip synchronously, so a failed attach errors here rather than on a later Read.
func (t *GRPCTransport) Exec(ctx context.Context, containerID string, cmd []string) (io.ReadCloser, error) {
	return t.startExec(ctx, containerID, cmd, nil, execAttach{})
}

// ExecWithInput drains stdin concurrently with output, so a command that writes while reading does not deadlock.
func (t *GRPCTransport) ExecWithInput(ctx context.Context, containerID string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	if stdin == nil {
		// The remote command gets a real stdin pipe either way, so it
		// needs an EOF from somewhere or it waits forever.
		stdin = bytes.NewReader(nil)
	}
	return t.startExec(ctx, containerID, cmd, stdin, execAttach{stdin: true})
}

// ExecTTY runs over the usual exec stream; the PTY lives on the agent and this end only adds resize frames.
func (t *GRPCTransport) ExecTTY(ctx context.Context, containerID string, opts docker.ExecTTYOptions) (docker.ExecSession, error) {
	// The caller drives input by calling Write, so the pipe stands in for
	// the source reader an ordinary exec would have handed startExec, and
	// pumpStdin's existing credit accounting covers the terminal too.
	inR, inW := io.Pipe()

	rc, err := t.startExec(ctx, containerID, opts.Cmd, inR, execAttach{stdin: true, tty: true, opts: opts})
	if err != nil {
		_ = inW.Close()
		return nil, err
	}

	stream, ok := rc.(*execStream)
	if !ok {
		_ = inW.Close()
		_ = rc.Close()
		return nil, errors.New("agent: exec tty: unexpected stream type")
	}
	sess := &execTTYStream{execStream: stream, in: inW}
	go sess.closeInputOnEnd()
	return sess, nil
}

// execAttach is startExec's set of exec-shape options, grouped rather
// than passed as a run of bare booleans at the call site.
type execAttach struct {
	archive *agentpb.ArchiveOp
	file    *agentpb.FileOp
	// volumeFile selects a confined volume file operation.
	volumeFile *agentpb.VolumeFileOp
	// imageLoad feeds stdin into the node's image store.
	imageLoad *agentpb.ImageLoadOp
	// chunk is the stdin frame size, 0 means execChunkBytes.
	chunk int
	stdin bool
	tty   bool
	opts  docker.ExecTTYOptions
}

func (t *GRPCTransport) startExec(ctx context.Context, containerID string, cmd []string, stdin io.Reader, attach execAttach) (io.ReadCloser, error) {
	rc, _, err := t.startExecAck(ctx, containerID, cmd, stdin, attach)
	return rc, err
}

func (t *GRPCTransport) startExecAck(ctx context.Context, containerID string, cmd []string, stdin io.Reader, attach execAttach) (io.ReadCloser, *agentpb.AgentResponse, error) {
	execID, err := randomRequestID()
	if err != nil {
		return nil, nil, err
	}

	// Subscribe before issuing the call: the agent starts relaying output
	// the moment it has attached, which can be before this side has even
	// seen the acknowledgment.
	sub := t.mux.subscribeExec(execID)
	if sub == nil {
		return nil, nil, ErrSessionClosed
	}

	req := &agentpb.ExecRequest{
		ContainerId: containerID,
		Cmd:         cmd,
		AttachStdin: attach.stdin,
		Tty:         attach.tty,
		Archive:     attach.archive,
		File:        attach.file,
		VolumeFile:  attach.volumeFile,
		ImageLoad:   attach.imageLoad,
	}
	if attach.tty {
		req.Env = attach.opts.Env
		req.TtySize = ttySizeToPB(attach.opts.Size)
	}

	ack, callErr := t.mux.CallWithID(ctx, execID, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_Exec{Exec: req},
	})
	if callErr != nil {
		t.mux.unsubscribeExec(execID)
		// The acknowledgment may have failed only on this side (a caller
		// whose ctx expired mid-attach), so tell the agent to drop the
		// exec rather than leave it running for nobody.
		_ = t.mux.sendExecCancel(execID)
		return nil, nil, callErr
	}

	s := &execStream{mux: t.mux, execID: execID, sub: sub, ctx: ctx, done: make(chan struct{})}
	go s.watchContext()
	if attach.stdin {
		go s.pumpStdin(stdin, attach.chunk)
	}
	return s, ack, nil
}

// errExecStreamClosed is what a Read blocked on a stream the caller
// closed returns, distinct from io.EOF (the command's own clean end).
var errExecStreamClosed = errors.New("agent: exec stream closed")

// Cancels the remote exec if the caller gives up early, and refunds flow-control credit as bytes are consumed.
type execStream struct {
	mux    *mux
	execID string
	sub    *execSub
	ctx    context.Context

	done      chan struct{}
	closeOnce sync.Once

	// Read's own state, single-goroutine by io.Reader's contract.
	rem      []byte
	finished error
	consumed uint32
}

func (s *execStream) Read(p []byte) (int, error) {
	for {
		if len(s.rem) > 0 {
			n := copy(p, s.rem)
			s.rem = s.rem[n:]
			return n, nil
		}
		if s.finished != nil {
			return 0, s.finished
		}

		select {
		case frame, ok := <-s.sub.out:
			if !ok {
				s.finished = s.sub.failure()
				if s.finished == nil {
					s.finished = ErrSessionClosed
				}
				s.finish()
				return 0, s.finished
			}
			if chunk := frame.GetChunk(); len(chunk) > 0 {
				s.rem = chunk
				s.creditOne()
				continue
			}
			if failure := frame.GetFailure(); failure != nil {
				s.finished = execFailureToError(failure)
				s.finish()
				return 0, s.finished
			}
			if frame.GetEof() {
				s.finished = io.EOF
				s.finish()
				return 0, io.EOF
			}
		case <-s.done:
			if err := s.ctx.Err(); err != nil {
				return 0, err
			}
			return 0, errExecStreamClosed
		case <-s.ctx.Done():
			return 0, s.ctx.Err()
		}
	}
}

// Close releases the subscription and, if the command is still running,
// tells the agent to stop it. Idempotent, and a no-op cancel once the
// stream already ended on its own.
func (s *execStream) Close() error {
	first := false
	s.closeOnce.Do(func() {
		first = true
		close(s.done)
	})
	if !first {
		return nil
	}
	s.mux.unsubscribeExec(s.execID)
	return s.mux.sendExecCancel(s.execID)
}

// finish marks the stream ended by the agent rather than by the caller,
// so a later Close neither cancels an already-finished exec nor reports
// an error for failing to.
func (s *execStream) finish() {
	s.mux.unsubscribeExec(s.execID)
	s.closeOnce.Do(func() { close(s.done) })
}

func (s *execStream) watchContext() {
	select {
	case <-s.ctx.Done():
		_ = s.Close()
	case <-s.done:
	}
}

// creditOne refunds the agent's output window in batches: without it the
// agent stops sending once execWindowFrames frames are unacknowledged.
func (s *execStream) creditOne() {
	s.consumed++
	if s.consumed < execCreditBatch {
		return
	}
	frames := s.consumed
	s.consumed = 0
	// A failed credit means the session is gone, which the next Read
	// discovers on its own; there is nothing to recover here.
	_ = s.mux.sendExecCredit(s.execID, frames)
}

// A read failure is sent as an explicit error, not EOF, so a truncated restore fails instead of looking complete.
func (s *execStream) pumpStdin(r io.Reader, chunkBytes int) {
	if chunkBytes <= 0 {
		chunkBytes = execChunkBytes
	}
	buf := make([]byte, chunkBytes)
	credit := uint32(execWindowFrames)

	for {
		if credit == 0 {
			select {
			case refund, ok := <-s.sub.credit:
				if !ok {
					return
				}
				credit += refund
			case <-s.done:
				return
			case <-s.ctx.Done():
				return
			}
			continue
		}

		n, readErr := r.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			if err := s.mux.sendExecInput(&agentpb.ExecInput{ExecId: s.execID, Chunk: chunk}); err != nil {
				return
			}
			credit--
		}
		if readErr != nil {
			final := &agentpb.ExecInput{ExecId: s.execID, Eof: true}
			if !errors.Is(readErr, io.EOF) {
				final = &agentpb.ExecInput{ExecId: s.execID, Error: readErr.Error()}
			}
			_ = s.mux.sendExecInput(final)
			return
		}
	}
}

// execTTYStream is ExecTTY's docker.ExecSession: an ordinary exec stream
// for the output direction, a pipe into pumpStdin for the input one, and
// a resize frame on top.
type execTTYStream struct {
	*execStream
	in *io.PipeWriter
}

func (s *execTTYStream) Write(p []byte) (int, error) {
	return s.in.Write(p)
}

func (s *execTTYStream) Resize(_ context.Context, size docker.TTYSize) error {
	return s.mux.sendExecResize(s.execID, size)
}

func (s *execTTYStream) Close() error {
	_ = s.in.Close()
	return s.execStream.Close()
}

// closeInputOnEnd unblocks a Write waiting on a session that already
// ended (the remote command exited, the caller closed), which would
// otherwise wait forever on a pipe pumpStdin has stopped draining.
func (s *execTTYStream) closeInputOnEnd() {
	<-s.done
	_ = s.in.CloseWithError(errExecStreamClosed)
}

func execFailureToError(f *agentpb.ExecFailure) error {
	if exit := f.GetExit(); exit != nil {
		return &docker.ExecExitError{
			Cmd:       exit.GetCmd(),
			Container: exit.GetContainer(),
			ExitCode:  int(exit.GetExitCode()),
			Stderr:    exit.GetStderr(),
		}
	}
	return errors.New(f.GetMessage())
}

// EnsureNetwork implements Transport (docker.Runtime).
func (t *GRPCTransport) EnsureNetwork(ctx context.Context, name string) (string, error) {
	resp, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_EnsureNetwork{EnsureNetwork: &agentpb.EnsureNetworkRequest{Name: name}},
	})
	if err != nil {
		return "", err
	}
	return resp.GetEnsureNetwork().GetId(), nil
}

// EnsureLabeledNetwork implements docker.LabeledNetworkEnsurer over the agent stream.
func (t *GRPCTransport) EnsureLabeledNetwork(ctx context.Context, name string, labels map[string]string) (string, error) {
	resp, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_EnsureNetwork{EnsureNetwork: &agentpb.EnsureNetworkRequest{Name: name, Labels: labels}},
	})
	if err != nil {
		return "", err
	}
	return resp.GetEnsureNetwork().GetId(), nil
}

// RemoveNetwork implements Transport (docker.Runtime).
func (t *GRPCTransport) RemoveNetwork(ctx context.Context, name string) error {
	_, err := t.destructive(ctx, "remove_network", func(tok uint64, tg string) *agentpb.AgentRequest {
		return &agentpb.AgentRequest{Op: &agentpb.AgentRequest_RemoveNetwork{RemoveNetwork: &agentpb.RemoveNetworkRequest{Name: name, FenceToken: tok, FenceTarget: tg}}}
	})
	return err
}

// NetworkConnect implements Transport (docker.Runtime).
func (t *GRPCTransport) NetworkConnect(ctx context.Context, network, containerID string) error {
	_, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_NetworkConnect{NetworkConnect: &agentpb.NetworkConnectRequest{Network: network, ContainerId: containerID}},
	})
	return err
}

// CapNetworkAliases means the agent reads a container's networks and connects with DNS
// aliases. An older agent is never asked, so held releases on its node keep their names.
const CapNetworkAliases = "network_aliases"

// ErrNetworkAliasesUnsupported is returned when the node runtime cannot read or set network aliases.
var ErrNetworkAliasesUnsupported = errors.New("agent: this node's container runtime cannot read or set network aliases")

var _ docker.NodeNetworkAliasRuntime = (*GRPCTransport)(nil)

// NodeNetworkAliasesSupported implements docker.NodeNetworkAliasRuntime.
func (t *GRPCTransport) NodeNetworkAliasesSupported() bool { return t.caps.has(CapNetworkAliases) }

// PipelineServicesSupported reports whether the agent can run pipeline services safely: apply their
// limits, report their health and delete their anonymous volumes. Volume removal has no capability of
// its own, so the first one added after it stands in.
func (t *GRPCTransport) PipelineServicesSupported() bool {
	return t.caps.has(CapContainerSpecRuntime) && t.caps.has(CapContainerInspect) && t.caps.has(CapMonitorProbe)
}

// NodeContainerNetworks implements docker.NodeNetworkAliasRuntime.
func (t *GRPCTransport) NodeContainerNetworks(ctx context.Context, containerID string) ([]docker.ContainerNetworkDetail, error) {
	if !t.NodeNetworkAliasesSupported() {
		return nil, ErrAgentLacksCapability
	}
	resp, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_ContainerNetworks{ContainerNetworks: &agentpb.ContainerNetworksRequest{ContainerId: containerID}},
	})
	if err != nil {
		return nil, fmt.Errorf("agent: read container networks: %w", err)
	}
	r := resp.GetContainerNetworks()
	if r == nil {
		return nil, errors.New("agent: read container networks: empty response")
	}
	out := make([]docker.ContainerNetworkDetail, 0, len(r.GetNetworks()))
	for _, n := range r.GetNetworks() {
		out = append(out, docker.ContainerNetworkDetail{Name: n.GetName(), IP: n.GetIp(), Aliases: n.GetAliases()})
	}
	return out, nil
}

// NodeNetworkConnectAliased implements docker.NodeNetworkAliasRuntime.
func (t *GRPCTransport) NodeNetworkConnectAliased(ctx context.Context, network, containerID string, aliases []string) error {
	if !t.NodeNetworkAliasesSupported() {
		return ErrAgentLacksCapability
	}
	_, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_NetworkConnect{NetworkConnect: &agentpb.NetworkConnectRequest{Network: network, ContainerId: containerID, Aliases: aliases}},
	})
	return err
}

// NetworkDisconnect implements Transport (docker.Runtime).
func (t *GRPCTransport) NetworkDisconnect(ctx context.Context, network, containerID string, force bool) error {
	_, err := t.destructive(ctx, "network_disconnect", func(tok uint64, tg string) *agentpb.AgentRequest {
		return &agentpb.AgentRequest{Op: &agentpb.AgentRequest_NetworkDisconnect{NetworkDisconnect: &agentpb.NetworkDisconnectRequest{Network: network, ContainerId: containerID, Force: force, FenceToken: tok, FenceTarget: tg}}}
	})
	return err
}

// ListNetworksByPrefix implements Transport (docker.Runtime).
func (t *GRPCTransport) ListNetworksByPrefix(ctx context.Context, prefix string) ([]docker.NetworkInfo, error) {
	resp, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_ListNetworksByPrefix{ListNetworksByPrefix: &agentpb.ListNetworksByPrefixRequest{Prefix: prefix}},
	})
	if err != nil {
		return nil, err
	}
	return networkInfosFromPB(resp.GetListNetworksByPrefix().GetNetworks()), nil
}

// ApplyMesh lives on meshTransport, not Transport, so container-only callers never see mesh dispatch.
func (t *GRPCTransport) ApplyMesh(ctx context.Context, cfg network.DeviceConfig) (network.NodeIdentity, error) {
	resp, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_ApplyMesh{ApplyMesh: &agentpb.ApplyMeshRequest{Config: deviceConfigToPB(cfg)}},
	})
	if err != nil {
		return network.NodeIdentity{}, err
	}
	return nodeIdentityFromPB(resp.GetApplyMesh().GetIdentity())
}

// RotateMeshKey asks this transport's own node to rotate its mesh key and
// returns the change. Part of meshTransport, same reasoning as ApplyMesh
// above.
func (t *GRPCTransport) RotateMeshKey(ctx context.Context) (network.RotationResult, error) {
	resp, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_RotateMeshKey{RotateMeshKey: &agentpb.RotateMeshKeyRequest{}},
	})
	if err != nil {
		return network.RotationResult{}, err
	}
	got := resp.GetRotateMeshKey()
	oldKey, err := network.ParseKey(got.GetOldPublicKey())
	if err != nil {
		return network.RotationResult{}, fmt.Errorf("agent: rotate mesh key: parse old public key: %w", err)
	}
	newKey, err := network.ParseKey(got.GetNewPublicKey())
	if err != nil {
		return network.RotationResult{}, fmt.Errorf("agent: rotate mesh key: parse new public key: %w", err)
	}
	return network.RotationResult{OldPublicKey: oldKey, NewPublicKey: newKey}, nil
}

// EnsureVolume implements Transport (docker.Runtime).
func (t *GRPCTransport) EnsureVolume(ctx context.Context, name string) error {
	return t.EnsureOwnedVolume(ctx, name, docker.VolumeOwner{})
}

// EnsureOwnedVolume implements docker.OwnedVolumeEnsurer so the owner check runs on the node's own Docker.
// An agent that predates the owner fields ignores them and does a plain ensure.
func (t *GRPCTransport) EnsureOwnedVolume(ctx context.Context, name string, owner docker.VolumeOwner) error {
	_, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_EnsureVolume{EnsureVolume: &agentpb.EnsureVolumeRequest{
			Name: name, OwnerApp: owner.App, OwnerService: owner.Service, OwnerVolume: owner.Name,
		}},
	})
	return err
}

// EnsureShareVolume implements docker.ShareVolumeEnsurer so the share is mounted by the node's own Docker.
func (t *GRPCTransport) EnsureShareVolume(ctx context.Context, share docker.ShareVolume) error {
	_, err := t.mux.Call(ctx, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_EnsureShareVolume{EnsureShareVolume: &agentpb.EnsureShareVolumeRequest{
			Name: share.Name, DriverOpts: share.DriverOpts, Address: share.Address,
		}},
	})
	if err != nil && strings.Contains(err.Error(), "unknown request op") {
		return errors.New("agent: this node's agent is too old to mount network shares, upgrade it")
	}
	return err
}

// Events relays WatchEvents over mux and drops events under backpressure rather than blocking the shared recv loop.
func (t *GRPCTransport) Events(ctx context.Context) (<-chan docker.Event, <-chan error) {
	events := make(chan docker.Event)
	errs := make(chan error, 1)

	watchID, err := randomRequestID() // same shape, a different logical ID space
	if err != nil {
		errs <- err
		close(events)
		close(errs)
		return events, errs
	}

	sub := t.mux.subscribe(watchID)
	if sub == nil {
		errs <- ErrSessionClosed
		close(events)
		close(errs)
		return events, errs
	}

	// The WatchEvents round trip runs in the goroutine so this call returns immediately, as callers rely on a non-blocking Events.
	go func() {
		defer close(events)
		defer close(errs)
		defer t.mux.unsubscribe(watchID)

		if _, callErr := t.mux.Call(ctx, &agentpb.AgentRequest{
			Op: &agentpb.AgentRequest_WatchEvents{WatchEvents: &agentpb.WatchEventsRequest{WatchId: watchID}},
		}); callErr != nil {
			errs <- callErr
			return
		}

		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-sub:
				if !ok {
					return
				}
				events <- docker.Event{
					Action:        docker.EventAction(ev.GetAction()),
					ContainerName: ev.GetContainerName(),
					Time:          timestampFromPB(ev.GetTime()),
				}
			}
		}
	}()

	return events, errs
}
