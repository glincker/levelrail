package build

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/glincker/levelrail/internal/build/driverpb"
)

// DriverProtocolVersion is the build driver protocol version this host speaks.
const DriverProtocolVersion uint32 = 1

// Internal caps, not user settings: they only bound how long the host waits on
// a misbehaving driver, never how long a healthy build may run.
const (
	driverCancelWaitCap = 30 * time.Second
	driverDescribeCap   = 10 * time.Second
)

var (
	// ErrDriverProtocol is returned when a driver speaks an unsupported protocol version.
	ErrDriverProtocol = errors.New("build driver protocol mismatch")
	// ErrDriverTerminalFrame is returned when a driver breaks the exactly-one-terminal-frame rule.
	ErrDriverTerminalFrame = errors.New("build driver terminal frame violation")
	// ErrDriverSecretRef is returned when a build secret has no reference to hand the driver.
	ErrDriverSecretRef = errors.New("build secret has no reference for the driver")
	// ErrDriverUnsupported is returned for a request the driver cannot honor.
	ErrDriverUnsupported = errors.New("build driver does not support this request")
)

// DriverFailure is the terminal failure frame of a driver build.
type DriverFailure struct {
	Code      string
	Message   string
	Retryable bool
}

func (f *DriverFailure) Error() string {
	return fmt.Sprintf("build driver failed (%s): %s", f.Code, f.Message)
}

// GRPCDriverOption configures a GRPCDriver.
type GRPCDriverOption func(*GRPCDriver)

// WithDriverSecretRefs maps a build secret id to the reference the driver resolves on its node.
func WithDriverSecretRefs(f func(id string) (string, bool)) GRPCDriverOption {
	return func(d *GRPCDriver) { d.secretRef = f }
}

// WithDriverImageSink receives image_chunk bytes when the driver ships the image as a tar.
func WithDriverImageSink(w io.Writer) GRPCDriverOption { return func(d *GRPCDriver) { d.sink = w } }

// WithDriverPlatform sets the target platform sent with every build.
func WithDriverPlatform(p string) GRPCDriverOption { return func(d *GRPCDriver) { d.platform = p } }

// WithDriverCacheConfig sets the cache backends reported by CacheConfig.
func WithDriverCacheConfig(c CacheConfig) GRPCDriverOption {
	return func(d *GRPCDriver) { d.cache = c }
}

// WithDriverLabels sets labels sent with every build.
func WithDriverLabels(l map[string]string) GRPCDriverOption {
	return func(d *GRPCDriver) { d.labels = l }
}

// GRPCDriver is a Driver backed by an out-of-process build driver over a unix socket.
type GRPCDriver struct {
	conn      *grpc.ClientConn
	cli       driverpb.BuildDriverClient
	info      DriverInfo
	kinds     map[driverpb.BuildKind]bool
	secretRef func(id string) (string, bool)
	sink      io.Writer
	platform  string
	cache     CacheConfig
	labels    map[string]string

	mu    sync.Mutex
	sizes map[string]int64
}

var _ Driver = (*GRPCDriver)(nil)

// DialGRPCDriver connects to a driver listening on socketPath and runs Describe.
func DialGRPCDriver(ctx context.Context, socketPath string, opts ...GRPCDriverOption) (*GRPCDriver, error) {
	conn, err := grpc.NewClient("unix:"+socketPath, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("build driver: dial %s: %w", socketPath, err)
	}
	d := &GRPCDriver{conn: conn, cli: driverpb.NewBuildDriverClient(conn), sizes: map[string]int64{}}
	for _, o := range opts {
		o(d)
	}
	if err := d.describe(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return d, nil
}

// Close releases the connection.
func (d *GRPCDriver) Close() error { return d.conn.Close() }

func (d *GRPCDriver) describe(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, driverDescribeCap)
	defer cancel()
	resp, err := d.cli.Describe(ctx, &driverpb.DescribeRequest{HostProtocolVersions: []uint32{DriverProtocolVersion}}, grpc.WaitForReady(true))
	if err != nil {
		return fmt.Errorf("build driver: describe: %w", err)
	}
	if resp.GetProtocolVersion() != DriverProtocolVersion {
		return fmt.Errorf("%w: driver %q speaks version %d, host supports %d",
			ErrDriverProtocol, resp.GetName(), resp.GetProtocolVersion(), DriverProtocolVersion)
	}
	if resp.GetName() == "" {
		return fmt.Errorf("%w: driver reported no name", ErrDriverProtocol)
	}
	c := resp.GetCapabilities()
	d.info = DriverInfo{Name: resp.GetName(), Capabilities: DriverCapabilities{
		StageEvents:   c.GetStageEvents(),
		PerStageCache: c.GetPerStageCache(),
		Cancel:        c.GetCancel(),
		Rootless:      c.GetRootless(),
		NeedsDaemon:   c.GetNeedsDaemon(),
		Platforms:     append([]string{}, c.GetPlatforms()...),
	}}
	d.kinds = map[driverpb.BuildKind]bool{}
	for _, k := range c.GetKinds() {
		d.kinds[k] = true
	}
	return nil
}

// Describe reports what the driver declared on connect.
func (d *GRPCDriver) Describe() DriverInfo { return d.info }

// CacheConfig returns the cache backends configured for this driver.
func (d *GRPCDriver) CacheConfig() CacheConfig { return d.cache }

// ImageSize reports the size the driver gave for tag, 0 when unknown.
func (d *GRPCDriver) ImageSize(_ context.Context, tag string) int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.sizes[tag]
}

// Build runs a Dockerfile build on the driver.
func (d *GRPCDriver) Build(ctx context.Context, req Request, progress func(ProgressEvent)) (*Result, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	if req.Push != nil {
		return nil, fmt.Errorf("%w: registry push", ErrDriverUnsupported)
	}
	secrets, err := d.secretRefs(secretIDs(req.Secrets))
	if err != nil {
		return nil, err
	}
	pb := &driverpb.BuildRequest{
		Kind:           driverpb.BuildKind_BUILD_KIND_DOCKERFILE,
		Tag:            req.Tag,
		Context:        &driverpb.ContextRef{Source: &driverpb.ContextRef_LocalPath{LocalPath: req.ContextDir}},
		DockerfilePath: req.dockerfilePath(),
		Target:         req.Target,
		BuildArgs:      req.BuildArgs,
		Secrets:        secrets,
		Cache:          &driverpb.CacheHints{NoCache: req.NoCache, CacheId: DriverCacheID(d.info.Name, req.cacheID())},
		Network:        networkToProto(req.Network),
	}
	return d.run(ctx, pb, progress)
}

// BuildRailpack runs a Railpack build on the driver.
func (d *GRPCDriver) BuildRailpack(ctx context.Context, req RailpackRequest, progress func(ProgressEvent)) (*Result, error) {
	if req.SourceDir == "" {
		return nil, ErrRailpackSourceDirRequired
	}
	if req.Tag == "" {
		return nil, ErrRailpackTagRequired
	}
	if req.Push != nil {
		return nil, fmt.Errorf("%w: registry push", ErrDriverUnsupported)
	}
	opts := map[string]string{}
	if req.Provider != "" {
		opts["provider"] = req.Provider
	}
	pb := &driverpb.BuildRequest{
		Kind:      driverpb.BuildKind_BUILD_KIND_RAILPACK,
		Tag:       req.Tag,
		Context:   &driverpb.ContextRef{Source: &driverpb.ContextRef_LocalPath{LocalPath: req.SourceDir}},
		BuildArgs: req.Env,
		Cache:     &driverpb.CacheHints{CacheId: DriverCacheID(d.info.Name, SanitizeCacheID(req.CacheID, req.Tag))},
		Network:   networkToProto(req.Network),
		Options:   opts,
	}
	return d.run(ctx, pb, progress)
}

func secretIDs(m map[string][]byte) []string {
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// secretRefs turns ids into references; a value is never read, so none can reach the wire.
func (d *GRPCDriver) secretRefs(ids []string) ([]*driverpb.SecretRef, error) {
	var out []*driverpb.SecretRef
	for _, id := range ids {
		ref, ok := "", false
		if d.secretRef != nil {
			ref, ok = d.secretRef(id)
		}
		if !ok || ref == "" {
			return nil, fmt.Errorf("%w: %q", ErrDriverSecretRef, id)
		}
		out = append(out, &driverpb.SecretRef{Id: id, Ref: ref})
	}
	return out, nil
}

func networkToProto(n NetworkMode) driverpb.NetworkPolicy {
	switch n {
	case NetworkOpen:
		return driverpb.NetworkPolicy_NETWORK_POLICY_OPEN
	case NetworkNone:
		return driverpb.NetworkPolicy_NETWORK_POLICY_NONE
	case NetworkBlockPrivate:
		return driverpb.NetworkPolicy_NETWORK_POLICY_BLOCK_PRIVATE
	}
	return driverpb.NetworkPolicy_NETWORK_POLICY_UNSPECIFIED
}

func newBuildID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (d *GRPCDriver) run(ctx context.Context, pb *driverpb.BuildRequest, progress func(ProgressEvent)) (*Result, error) {
	if len(d.kinds) > 0 && !d.kinds[pb.Kind] {
		return nil, fmt.Errorf("%w: kind %s", ErrDriverUnsupported, pb.Kind)
	}
	pb.BuildId = newBuildID()
	pb.Platform = d.platform
	pb.Labels = d.labels
	if dl, ok := ctx.Deadline(); ok {
		pb.TimeoutSeconds = uint32(min(max(math.Ceil(time.Until(dl).Seconds()), 1), math.MaxUint32))
	}
	if progress == nil {
		progress = func(ProgressEvent) {}
	}

	// The stream outlives ctx so a cancel can read the driver's final frame.
	streamCtx, streamCancel := context.WithCancel(context.WithoutCancel(ctx))
	defer streamCancel()
	stream, err := d.cli.Build(streamCtx, pb)
	if err != nil {
		return nil, fmt.Errorf("build driver: start build: %w", err)
	}

	var cancelErr error
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		select {
		case <-ctx.Done():
			cancelErr = d.cancelRemote(ctx, pb.BuildId)
			streamCancel()
		case <-stop:
		}
	}()
	res, runErr := d.consume(stream, pb, progress)
	close(stop)
	wg.Wait()

	if ctx.Err() != nil {
		err := fmt.Errorf("build driver: %w", context.Cause(ctx))
		if cancelErr != nil {
			err = fmt.Errorf("%w (cancel: %w)", err, cancelErr)
		}
		return nil, err
	}
	return res, runErr
}

// cancelRemote returns only once the driver reports the work stopped, or the cap passes.
func (d *GRPCDriver) cancelRemote(ctx context.Context, buildID string) error {
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), driverCancelWaitCap)
	defer cancel()
	resp, err := d.cli.Cancel(cctx, &driverpb.CancelRequest{BuildId: buildID})
	if err != nil {
		return err
	}
	if resp.GetState() == driverpb.FinalState_FINAL_STATE_UNSPECIFIED {
		return fmt.Errorf("%w: cancel returned no final state", ErrDriverTerminalFrame)
	}
	return nil
}

// consume enforces the terminal rule: exactly one done or failure, nothing after it.
func (d *GRPCDriver) consume(stream grpc.ServerStreamingClient[driverpb.BuildEvent], pb *driverpb.BuildRequest, progress func(ProgressEvent)) (*Result, error) {
	var (
		res     *Result
		failure *DriverFailure
		term    bool
		cache   = map[string]ProgressEvent{}
	)
	for {
		ev, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			if !term {
				return nil, fmt.Errorf("%w: stream ended without a done or failure frame", ErrDriverTerminalFrame)
			}
			if failure != nil {
				return nil, failure
			}
			return res, nil
		}
		if err != nil {
			if term {
				return nil, fmt.Errorf("%w: stream error after the terminal frame: %w", ErrDriverTerminalFrame, err)
			}
			return nil, fmt.Errorf("build driver: stream: %w", err)
		}
		if term {
			return nil, fmt.Errorf("%w: frame after the terminal frame", ErrDriverTerminalFrame)
		}
		switch v := ev.GetEvent().(type) {
		case *driverpb.BuildEvent_Done:
			term = true
			res = d.resultFrom(pb, v.Done)
		case *driverpb.BuildEvent_Failure:
			term = true
			failure = &DriverFailure{Code: failureName(v.Failure.GetCode()), Message: v.Failure.GetMessage(), Retryable: v.Failure.GetRetryable()}
		case *driverpb.BuildEvent_ImageChunk:
			if d.sink == nil {
				return nil, fmt.Errorf("%w: image data with no sink", ErrDriverUnsupported)
			}
			if _, err := d.sink.Write(v.ImageChunk.GetData()); err != nil {
				return nil, fmt.Errorf("build driver: write image: %w", err)
			}
		default:
			pe, ok := ProgressFromProto(ev)
			if !ok {
				continue
			}
			pe = mergeCache(cache, pe, ev)
			progress(pe)
		}
	}
}

// mergeCache folds a stage's cache verdict into its end event, since the stage tracker reads cache from completed steps.
func mergeCache(seen map[string]ProgressEvent, pe ProgressEvent, ev *driverpb.BuildEvent) ProgressEvent {
	switch ev.GetEvent().(type) {
	case *driverpb.BuildEvent_CacheEvent:
		seen[pe.Stage] = pe
	case *driverpb.BuildEvent_StageEvent:
		if c, ok := seen[pe.Stage]; ok && pe.Completed {
			pe.CacheState, pe.Cached, pe.CacheWarning = c.CacheState, c.Cached, c.CacheWarning
		}
	}
	return pe
}

func (d *GRPCDriver) resultFrom(pb *driverpb.BuildRequest, done *driverpb.Done) *Result {
	tag := done.GetImageRef()
	if tag == "" {
		tag = pb.Tag
	}
	if n := done.GetSizeBytes(); n > 0 {
		d.mu.Lock()
		d.sizes[tag] = n
		d.mu.Unlock()
	}
	return &Result{Tag: tag, Duration: time.Duration(done.GetDurationMs()) * time.Millisecond, Digest: done.GetDigest()}
}

func failureName(c driverpb.FailureCode) string {
	switch c {
	case driverpb.FailureCode_FAILURE_CODE_INVALID_REQUEST:
		return "invalid_request"
	case driverpb.FailureCode_FAILURE_CODE_UNSUPPORTED:
		return "unsupported"
	case driverpb.FailureCode_FAILURE_CODE_BUILD_FAILED:
		return "build_failed"
	case driverpb.FailureCode_FAILURE_CODE_CANCELLED:
		return "cancelled"
	case driverpb.FailureCode_FAILURE_CODE_TIMEOUT:
		return "timeout"
	case driverpb.FailureCode_FAILURE_CODE_RESOURCE_EXHAUSTED:
		return "resource_exhausted"
	}
	return "internal"
}
