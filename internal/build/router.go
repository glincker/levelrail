package build

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
)

// NodeSource reports every node the control plane currently knows about,
// with whichever of them are reachable right now marked Online. Consulted
// per build rather than once at startup, so marking a node build-capable,
// or a build node dropping offline, takes effect on the next build
// instead of the next control-plane restart.
type NodeSource func(ctx context.Context) ([]NodeInfo, error)

// NodeBuilder runs a build on one specific node and streams the result
// back: progress as it happens, and the docker-save image tar into image.
// internal/agent's BuildDispatcher satisfies this over the agent
// transport; nothing in this package knows how a node is reached.
type NodeBuilder interface {
	BuildOnNode(ctx context.Context, nodeID string, req RemoteRequest, image io.Writer, progress func(ProgressEvent)) (*Result, error)
}

// Router is the build entry point the deploy pipeline calls: it picks a
// build node (SelectBuildNode, node.go) and either builds locally or
// dispatches, with the same method set and the same results either way.
type Router struct {
	local  Driver
	nodes  NodeSource
	remote NodeBuilder
	logger *slog.Logger
	// demand reports builds that fell back to the control plane (demand.go).
	demand demandSink

	// policy, query, loads and slotLimit feed ChooseBuildNode; all optional,
	// and with none set the choice is the original first online node.
	policy    func(ctx context.Context) Policy
	query     func(ctx context.Context, app string) Query
	loads     func() []NodeLoad
	slotLimit func(ctx context.Context, app string) int

	// load takes the image tar a dispatched build streamed back and puts
	// it in this control plane's own image store. A field rather than a
	// direct call so the dispatch path can be exercised without a live
	// Docker daemon.
	load func(ctx context.Context, r io.Reader, tag string, progress func(ProgressEvent)) error

	// transfer is the live registry transfer config; nil keeps the tar path.
	transfer func(ctx context.Context) TransferConfig

	// recorder signs and stores a record for a digest a remote builder pushed.
	recorder RecordSigner

	// platformWait is how long a build may wait for a runner of its platform; nil or zero never waits.
	platformWait func(ctx context.Context) time.Duration
	// waitPoll is the re-check interval of that wait; tests shorten it.
	waitPoll time.Duration

	// warmImages and warmPull feed WarmBaseImages; either nil turns warming off.
	warmImages func(ctx context.Context) []string
	warmPull   func(ctx context.Context, nodeID, ref string) error

	// instanceID labels every built image, see WithRouterInstance.
	instanceID string
}

// RouterOption configures optional Router behavior.
type RouterOption func(*Router)

// WithRouterLogger overrides the logger a dispatch decision is reported
// on. Defaults to slog.Default().
func WithRouterLogger(logger *slog.Logger) RouterOption {
	return func(r *Router) { r.logger = logger }
}

// WithRouterPolicy sets the live routing policy read on every build.
func WithRouterPolicy(f func(ctx context.Context) Policy) RouterOption {
	return func(r *Router) { r.policy = f }
}

// WithRouterQuery fills the per-app part of a placement: target architecture, labels, pinned or preferred runner.
func WithRouterQuery(f func(ctx context.Context, app string) Query) RouterOption {
	return func(r *Router) { r.query = f }
}

// WithRouterLoad supplies per-node slot usage, normally Limiter.Load.
func WithRouterLoad(f func() []NodeLoad) RouterOption {
	return func(r *Router) { r.loads = f }
}

// WithRouterSlotLimit supplies the slot limit assumed for a node that has not built yet.
func WithRouterSlotLimit(f func(ctx context.Context, app string) int) RouterOption {
	return func(r *Router) { r.slotLimit = f }
}

// WithRouterTransfer enables registry transfer: f is read on every build, so
// flipping build.transfer_mode applies live. Incomplete config falls back to tar.
func WithRouterTransfer(f func(ctx context.Context) TransferConfig) RouterOption {
	return func(r *Router) { r.transfer = f }
}

// WithRouterWarm enables base image warming: images is read each round so the
// setting applies live, and pull pulls one ref into one node's own image store.
func WithRouterWarm(images func(ctx context.Context) []string, pull func(ctx context.Context, nodeID, ref string) error) RouterOption {
	return func(r *Router) { r.warmImages, r.warmPull = images, pull }
}

// WithRouterPlatformWait lets a build wait up to the returned duration for a runner of its platform; zero keeps today's immediate fallback.
func WithRouterPlatformWait(f func(ctx context.Context) time.Duration) RouterOption {
	return func(r *Router) { r.platformWait = f }
}

// WithRouterInstance labels every image with the control plane that asked for it, so
// cleanup on a shared daemon removes only its own.
func WithRouterInstance(id string) RouterOption {
	return func(r *Router) { r.instanceID = id }
}

// NewRouter builds a Router over local. nodes and remote may both be nil,
// which pins every build to local: that is the single-node default, not a
// degraded mode.
func NewRouter(local *Client, nodes NodeSource, remote NodeBuilder, opts ...RouterOption) *Router {
	r := &Router{local: local, nodes: nodes, remote: remote, logger: slog.Default()}
	r.load = func(ctx context.Context, tar io.Reader, tag string, progress func(ProgressEvent)) error {
		return loadImage(ctx, local.docker, tar, tag, progress)
	}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// ErrNoImageLoader is returned when a remote build's image tar has nowhere to load.
var ErrNoImageLoader = errors.New("build: this control plane has no docker daemon to load a built image tar into, use registry transfer")

// NewDriverRouter builds a Router over a non-BuildKit local driver; an image tar sent back by a remote node is refused with ErrNoImageLoader.
func NewDriverRouter(local Driver, nodes NodeSource, remote NodeBuilder, opts ...RouterOption) *Router {
	r := &Router{local: local, nodes: nodes, remote: remote, logger: slog.Default()}
	r.load = func(context.Context, io.Reader, string, func(ProgressEvent)) error { return ErrNoImageLoader }
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// Build implements internal/deploy.ImageBuilder.
func (r *Router) Build(ctx context.Context, req Request, progress func(ProgressEvent)) (*Result, error) {
	req.InstanceID = r.instanceID
	res, err := r.build(ctx, req, progress)
	return res, r.withDriverHint(err)
}

func (r *Router) build(ctx context.Context, req Request, progress func(ProgressEvent)) (*Result, error) {
	// Applied before any driver so ko and Buildah refuse an unenforceable mode too.
	var err error
	if req.Network, err = EffectiveNetwork(ctx, req.Network); err != nil {
		return nil, err
	}
	reportContextSize(ctx, req, progress)
	want, err := r.wantPlatform(ctx, AppFor(ctx, req.Tag))
	if err != nil {
		return nil, err
	}
	nodeID, err := r.selectNode(ctx, AppFor(ctx, req.Tag))
	if err != nil {
		return nil, err
	}
	if nodeID == "" {
		if req.Platform, err = r.localPlatform(ctx, want); err != nil {
			return nil, err
		}
		if partFrom(ctx) != "" {
			return r.pushLocal(ctx, req.Tag, req.cacheID(), func(b partBuilder, push *PushGrant) (*Result, error) {
				req.Push = push
				return b.BuildPushed(ctx, req, progress)
			})
		}
		if auth, done := r.localCacheAuth(ctx, req); auth != nil {
			defer done()
			req.CacheAuth = auth
		}
		return r.local.Build(ctx, req, progress)
	}

	if len(req.Secrets) > 0 {
		return nil, ErrRemoteSecretsUnsupported
	}
	if req.S3Cache != nil {
		emitCacheWarning(progress, "build cache skipped: this build runs on a remote build node, which does not receive bucket credentials")
	}
	if req.Network, err = ResolveForDispatch(ctx); err != nil {
		return nil, err
	}
	remoteReq, err := NewRemoteRequest(req, r.local.CacheConfig())
	if err != nil {
		return nil, err
	}
	remoteReq.Driver = r.wireDriver()
	if remoteReq.Platform = want; want == "" {
		remoteReq.Platform = r.nodePlatform(ctx, nodeID)
	}
	return r.dispatchWith(ctx, nodeID, remoteReq, progress)
}

// nodePlatform is the container platform the chosen node builds for, empty when the node or its arch is unknown.
func (r *Router) nodePlatform(ctx context.Context, nodeID string) string {
	if r.nodes == nil {
		return ""
	}
	nodes, err := r.nodes(ctx)
	if err != nil {
		return ""
	}
	return platformForNode(nodes, nodeID)
}

// platformForNode maps a node id to the platform its images target; a Mac node builds for the Linux VM of its CPU.
func platformForNode(nodes []NodeInfo, id string) string {
	for _, n := range nodes {
		if n.ID == id && n.Arch != "" {
			return ContainerPlatform(n.Arch)
		}
	}
	return ""
}

// BuildRailpack implements internal/deploy.ImageBuilder.
func (r *Router) BuildRailpack(ctx context.Context, req RailpackRequest, progress func(ProgressEvent)) (*Result, error) {
	var nerr error
	if req.Network, nerr = EffectiveNetwork(ctx, req.Network); nerr != nil {
		return nil, nerr
	}
	// ko cannot run Railpack, so a Go app it can build goes to its own Build.
	// ko takes no build env, so an app that sets one stays on the Railpack path.
	goProvider := req.Provider == "" || strings.EqualFold(req.Provider, "go")
	if r.local != nil && strings.EqualFold(r.local.Describe().Name, driverKo) && goProvider && len(req.Env) == 0 {
		if target, ok := koGoTarget(ctx, req.SourceDir); ok {
			return r.Build(ctx, Request{
				ContextDir: req.SourceDir, RootDir: req.SourceDir, Tag: req.Tag, Target: target,
				Push: req.Push, CgroupParent: req.CgroupParent, Network: req.Network, CacheID: req.CacheID,
			}, progress)
		}
	}
	req.InstanceID = r.instanceID
	res, err := r.buildRailpack(ctx, req, progress)
	return res, r.withDriverHint(err)
}

func (r *Router) buildRailpack(ctx context.Context, req RailpackRequest, progress func(ProgressEvent)) (*Result, error) {
	want, err := r.wantPlatform(ctx, AppFor(ctx, req.Tag))
	if err != nil {
		return nil, err
	}
	nodeID, err := r.selectNode(ctx, AppFor(ctx, req.Tag))
	if err != nil {
		return nil, err
	}
	if nodeID == "" {
		if req.Platform, err = r.localPlatform(ctx, want); err != nil {
			return nil, err
		}
		if partFrom(ctx) != "" {
			return r.pushLocal(ctx, req.Tag, req.CacheID, func(b partBuilder, push *PushGrant) (*Result, error) {
				req.Push = push
				return b.BuildRailpackPushed(ctx, req, progress)
			})
		}
		return r.local.BuildRailpack(ctx, req, progress)
	}

	if r.wireDriver() != "" {
		return nil, fmt.Errorf("%w: railpack builds on a node", ErrDriverUnsupported)
	}
	if req.Network, err = ResolveForDispatch(ctx); err != nil {
		return nil, err
	}
	remoteReq, err := NewRemoteRailpackRequest(req, r.local.CacheConfig())
	if err != nil {
		return nil, err
	}
	remoteReq.Platform = want
	return r.dispatchWith(ctx, nodeID, remoteReq, progress)
}

// wireDriver is the driver name sent to a node, empty for buildkit so older agents keep working.
func (r *Router) wireDriver() string {
	if r.local == nil {
		return ""
	}
	if name := r.local.Describe().Name; !strings.EqualFold(name, DriverBuildKit) {
		return name
	}
	return ""
}

// SelectedNode names the node the next build would run on, "" for the local one.
func (r *Router) SelectedNode(ctx context.Context) string {
	return r.Decide(ctx, "").Node
}

// Decide places a build of app and says why. A failure to list nodes means the
// control plane, never a failed build.
func (r *Router) Decide(ctx context.Context, app string) Decision {
	d, err := r.decide(ctx, app)
	if err != nil {
		return Decision{Reason: "control plane: could not list build nodes", Kind: FallbackUnconfigured}
	}
	// A runner started on demand has no registry access, so a part never waits for one.
	if app != "" && d.Node == "" && d.Kind == FallbackPlatformMissing && partFrom(ctx) == "" {
		return r.waitForPlatform(ctx, app, d)
	}
	return d
}

// defaultPlatformWaitPoll is an internal cap on how often a waiting build re-checks placement, not a user setting.
const defaultPlatformWaitPoll = 5 * time.Second

// waitForPlatform holds a build whose platform has no runner while an elastic runner may appear. The Limiter decides before it takes a slot, so no slot is held.
func (r *Router) waitForPlatform(ctx context.Context, app string, d Decision) Decision {
	if r.platformWait == nil {
		return d
	}
	limit := r.platformWait(ctx)
	if limit <= 0 {
		return d
	}
	// Record the demand now: the build only reports it after this wait ends.
	r.demand.emit(r.logger, app, d)
	poll := r.waitPoll
	if poll <= 0 {
		poll = defaultPlatformWaitPoll
	}
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	tick := time.NewTicker(poll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return d
		case <-deadline.C:
			return d
		case <-tick.C:
			nd, err := r.decide(ctx, app)
			if err != nil {
				return d
			}
			if nd.Kind != FallbackPlatformMissing {
				return nd
			}
			d = nd
		}
	}
}

// ImageSize reports a built image's size in bytes from the local image store, 0 when unknown.
func (r *Router) ImageSize(ctx context.Context, tag string) int64 {
	return r.local.ImageSize(ctx, tag)
}

// selectNode honors a decision the Limiter already made for this build, so the
// slot it queued on and the node it dispatches to cannot disagree.
func (r *Router) selectNode(ctx context.Context, app string) (string, error) {
	report := func(d Decision) {
		if partFrom(ctx) == "" {
			r.demand.emit(r.logger, app, d)
		}
	}
	if d, ok := DecisionFrom(ctx); ok {
		report(d)
		return d.Node, blockedErr(d)
	}
	d, err := r.decide(ctx, app)
	if err == nil {
		report(d)
		err = blockedErr(d)
	}
	return d.Node, err
}

// blockedErr fails a build the policy refuses, carrying the actionable reason.
func blockedErr(d Decision) error {
	if d.Kind != FallbackControlPlaneBlocked {
		return nil
	}
	return fmt.Errorf("%w: %s", ErrControlPlaneBuildBlocked, d.Reason)
}

func (r *Router) decide(ctx context.Context, app string) (Decision, error) {
	if r.nodes == nil || r.remote == nil {
		return Decision{Reason: "control plane: no build nodes configured", Kind: FallbackUnconfigured}, nil
	}
	nodes, err := r.nodes(ctx)
	if err != nil {
		return Decision{}, fmt.Errorf("build: list build nodes: %w", err)
	}
	part := partFrom(ctx)
	policy := r.policy
	if policy == nil {
		policy = currentRunnerPolicy()
	}
	if part != "" {
		nodes = r.partNodes(nodes)
		if policy == nil {
			policy = func(context.Context) Policy { return Policy{} }
		}
	}
	if policy == nil {
		id := SelectBuildNode(nodes)
		if id == "" {
			return Decision{Reason: "control plane: no build node is online and accepting work", Kind: FallbackNoNodeOnline}, nil
		}
		return Decision{Node: id, Reason: "first online build node"}, nil
	}
	if r.loads != nil {
		nodes = ApplyLoad(nodes, r.loads(), r.defaultSlots(ctx, app))
	}
	var q Query
	if r.query != nil {
		q = r.query(ctx, app)
	}
	q.App = app
	if p := PlatformFrom(ctx); p != "" {
		q.TargetArch = p
	}
	if part != "" {
		q.TargetArch = part
		// A pinned runner builds only the part for its own CPU type.
		if q.Pinned != "" && !SamePlatform(platformForNode(nodes, q.Pinned), part) {
			q.Pinned = ""
		}
	}
	if r.local != nil {
		q.Driver = r.local.Describe().Name
	}
	p := policy(ctx)
	if p.Now.IsZero() {
		p.Now = time.Now()
	}
	return r.targetServer(ctx, nodes, q, p, ChooseBuildNode(nodes, q, p)), nil
}

func (r *Router) defaultSlots(ctx context.Context, app string) int {
	if r.slotLimit == nil {
		return 0
	}
	return r.slotLimit(ctx, app)
}

type decisionKey struct{}

// WithDecision carries a placement through the build call chain.
func WithDecision(ctx context.Context, d Decision) context.Context {
	return context.WithValue(ctx, decisionKey{}, d)
}

// DecisionFrom returns the placement already made for this build, if any.
func DecisionFrom(ctx context.Context) (Decision, bool) {
	d, ok := ctx.Value(decisionKey{}).(Decision)
	return d, ok
}

// ApplyLoad copies slot usage onto nodes; a node without usage gets defaultTotal slots, 0 meaning unknown.
func ApplyLoad(nodes []NodeInfo, loads []NodeLoad, defaultTotal int) []NodeInfo {
	byNode := make(map[string]NodeLoad, len(loads))
	for _, l := range loads {
		byNode[l.Node] = l
	}
	out := make([]NodeInfo, len(nodes))
	copy(out, nodes)
	for i := range out {
		l, ok := byNode[out[i].ID]
		out[i].SlotsTotal = defaultTotal
		if ok {
			out[i].SlotsUsed, out[i].Waiting = l.Running, l.Waiting
			if l.Limit > 0 {
				out[i].SlotsTotal = l.Limit
			}
		}
	}
	return out
}

// dispatch runs req on nodeID and loads the image it streams back into
// this control plane's own image store, so a dispatched build leaves the
// platform in exactly the state a local one would have: only the CPU
// moved, not the result.
func (r *Router) dispatch(ctx context.Context, nodeID string, req RemoteRequest, progress func(ProgressEvent)) (*Result, error) {
	if progress == nil {
		progress = func(ProgressEvent) {}
	}
	r.logger.Info("build: dispatching to build node",
		slog.String("node_id", nodeID), slog.String("tag", req.Tag), slog.String("kind", string(req.Kind)))

	pipeR, pipeW := io.Pipe()
	eg, egCtx := errgroup.WithContext(ctx)

	var (
		res      *Result
		buildErr error
	)
	eg.Go(func() error {
		res, buildErr = r.remote.BuildOnNode(egCtx, nodeID, req, pipeW, progress)
		_ = pipeW.CloseWithError(buildErr)
		return buildErr
	})
	eg.Go(func() error {
		defer func() { _ = pipeR.Close() }()
		return r.load(egCtx, pipeR, req.Tag, progress)
	})

	err := eg.Wait()
	// The remote build's own error wins over the local image load's: a
	// build that never finished always breaks the load too, and only the
	// remote error says why it failed.
	if buildErr != nil {
		return nil, fmt.Errorf("build: on node %s: %w", nodeID, buildErr)
	}
	if err != nil {
		return nil, err
	}
	return res, nil
}

// WarmReport is one warming round: pulls that worked and the failures by node and image.
type WarmReport struct {
	Pulled   int
	Failures []string
}

// WarmBaseImages pulls the warm list onto every online, undrained build node.
// One failing node or image never stops the rest, and a slow node is bounded by timeout.
func (r *Router) WarmBaseImages(ctx context.Context, timeout time.Duration) WarmReport {
	var rep WarmReport
	if r.nodes == nil || r.warmImages == nil || r.warmPull == nil {
		return rep
	}
	images := r.warmImages(ctx)
	if len(images) == 0 {
		return rep
	}
	nodes, err := r.nodes(ctx)
	if err != nil {
		rep.Failures = append(rep.Failures, "list build nodes: "+err.Error())
		return rep
	}
	for _, n := range nodes {
		if n.Local || n.ID == "" || !n.AcceptsBuildWorkloads || !n.Online || n.Draining {
			continue
		}
		for _, ref := range images {
			if ctx.Err() != nil {
				return rep
			}
			pullCtx, cancel := context.WithTimeout(ctx, timeout)
			err := r.warmPull(pullCtx, n.ID, ref)
			cancel()
			if err != nil {
				rep.Failures = append(rep.Failures, fmt.Sprintf("%s on %s: %v", ref, n.Name, err))
				continue
			}
			rep.Pulled++
		}
	}
	return rep
}

// RunBaseWarm warms once, then again after every interval until ctx ends. The
// interval and timeout are read each round so a settings change applies live.
func (r *Router) RunBaseWarm(ctx context.Context, interval, timeout func(ctx context.Context) time.Duration) {
	for {
		rep := r.WarmBaseImages(ctx, timeout(ctx))
		for _, f := range rep.Failures {
			r.logger.Warn("build: warm base image failed", slog.String("detail", f))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval(ctx)):
		}
	}
}
