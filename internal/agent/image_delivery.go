package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagemove"
)

var (
	// ErrImageDeliveryUnsupported is returned when the node lacks a built image and its agent cannot receive one.
	ErrImageDeliveryUnsupported = errors.New("agent: this node's agent is too old to receive an image built on the control plane, upgrade the agent")
	// ErrImageSourceMissing is returned when neither the control plane nor the node holds a built image.
	ErrImageSourceMissing = errors.New("agent: the built image is no longer on the control plane, redeploy the app to build it again")
)

// ImageSource is the control plane's own image store.
type ImageSource interface {
	docker.ImageInspector
	SaveImage(ctx context.Context, ref string) (io.ReadCloser, error)
}

// ImageDeliveryLimits bound one transfer and how many run at once.
type ImageDeliveryLimits struct {
	Timeout     time.Duration
	MaxBytes    int64
	ChunkBytes  int
	Concurrency int
}

// ImageDelivery connects node transports to the control plane's image store.
type ImageDelivery struct {
	Source ImageSource
	// Built reports whether a build here produced ref. Any other image is left to a registry pull.
	Built func(ctx context.Context, ref string) (bool, error)
	// Limits is read once per transfer, so settings apply live.
	Limits func(ctx context.Context) ImageDeliveryLimits
	// Variant names the local copy that fits the node's CPU type when ref was built for several, "" when ref
	// itself does. The name may come with an error when that copy cannot be fetched. Nil means every image has one type.
	Variant func(ctx context.Context, nodeID, ref string) (string, error)
}

// WithImageDelivery lets node transports send images built on the control plane.
func WithImageDelivery(d ImageDelivery) Option {
	return func(s *Server) {
		if d.Source != nil && d.Built != nil && d.Limits != nil {
			s.images = newImageDeliverer(d)
		}
	}
}

// imageDeliverer is shared by all node sessions, so one image goes to one node once.
type imageDeliverer struct {
	ImageDelivery

	mu      sync.Mutex
	flights map[string]*imageFlight
	// sent maps a node and source image, by ID and by variant name, to the ID the node gave it, which differs
	// across image store types.
	sent   map[string]string
	active int
	freed  chan struct{}
}

type imageFlight struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	nodeID  string
	err     error
}

func newImageDeliverer(d ImageDelivery) *imageDeliverer {
	return &imageDeliverer{ImageDelivery: d, flights: map[string]*imageFlight{}, sent: map[string]string{}, freed: make(chan struct{})}
}

func deliveryKey(nodeID, ref, sourceID string) string {
	return nodeID + "\x00" + ref + "\x00" + sourceID
}

// deliveryState is what a delivery decision needs to know about one image.
type deliveryState struct {
	// sourceRef is the local reference to send, which the node receives under the name asked for.
	sourceRef string
	sourceID  string
	// labelID is the ID desired state knows the image by.
	labelID string
	nodeID  string
	present bool
}

// imageState compares the node's copy with the control plane's and fails when the image cannot get there.
func (t *GRPCTransport) imageState(ctx context.Context, ref string) (deliveryState, error) {
	if !t.caps.has(CapImageLoad) {
		// An older agent can still run a copy that is already there.
		found, err := t.ListImages(ctx, ref)
		if err != nil {
			return deliveryState{}, err
		}
		if len(found) == 0 {
			return deliveryState{}, fmt.Errorf("%w (image %s)", ErrImageDeliveryUnsupported, ref)
		}
		return deliveryState{present: true}, nil
	}
	sourceID, err := t.images.Source.InspectImageID(ctx, ref)
	if err != nil {
		return deliveryState{}, fmt.Errorf("agent: inspect the built image: %w", err)
	}
	onNode, err := t.inspectImage(ctx, ref)
	if err != nil {
		return deliveryState{}, err
	}
	st := deliveryState{sourceRef: ref, sourceID: sourceID, labelID: sourceID, nodeID: onNode.GetId()}
	if t.images.Variant != nil {
		if err := t.useVariant(ctx, ref, &st); err != nil || st.present {
			return st, err
		}
	}
	switch {
	case st.sourceID == "" && st.nodeID == "":
		return st, fmt.Errorf("%w (image %s)", ErrImageSourceMissing, ref)
	case st.sourceID == "" || st.sourceID == st.nodeID:
		st.present = true
	default:
		st.present = t.images.wasSent(t.nodeID, ref, st.sourceID, st.nodeID)
	}
	return st, nil
}

// useVariant points st at the copy that fits the node's CPU type. When that copy cannot be had here, the
// node's image only counts if it is the one sent as that variant: the tag alone may hold another build.
func (t *GRPCTransport) useVariant(ctx context.Context, ref string, st *deliveryState) error {
	variant, lookupErr := t.images.Variant(ctx, t.nodeID, ref)
	if lookupErr != nil {
		lookupErr = fmt.Errorf("agent: find the image for this node's CPU type: %w", lookupErr)
	}
	if variant == "" {
		return lookupErr
	}
	partID, err := t.images.Source.InspectImageID(ctx, variant)
	if err != nil {
		return fmt.Errorf("agent: inspect the built image: %w", err)
	}
	if st.labelID == "" {
		// The lookup restores a main image that was gone.
		if st.labelID, err = t.images.Source.InspectImageID(ctx, ref); err != nil {
			return fmt.Errorf("agent: inspect the built image: %w", err)
		}
	}
	missing := fmt.Errorf("%w (image %s)", ErrImageSourceMissing, ref)
	if st.labelID == "" {
		return errors.Join(missing, lookupErr)
	}
	st.sourceRef, st.sourceID = variant, partID
	if partID != "" {
		return nil
	}
	if t.images.wasSent(t.nodeID, ref, variant, st.nodeID) {
		st.present = true
		return nil
	}
	if lookupErr != nil {
		return lookupErr
	}
	return missing
}

// CheckImageDelivery reports why ref could not run on this node, nil when it is there, can be sent,
// or is not an image built here.
func (t *GRPCTransport) CheckImageDelivery(ctx context.Context, ref string) error {
	if t.images == nil || ref == "" {
		return nil
	}
	built, err := t.images.Built(ctx, ref)
	if err != nil || !built {
		return err
	}
	_, err = t.imageState(ctx, ref)
	return err
}

// deliverImage puts an image built on the control plane on the node unless it is already there.
// handled is false for any other image. sourceID is set when the node knows the image by another ID.
func (t *GRPCTransport) deliverImage(ctx context.Context, ref string) (sourceID string, handled bool, err error) {
	if t.images == nil || ref == "" {
		return "", false, nil
	}
	built, err := t.images.Built(ctx, ref)
	if err != nil {
		return "", false, fmt.Errorf("agent: look up the image's build: %w", err)
	}
	if !built {
		return "", false, nil
	}
	st, err := t.imageState(ctx, ref)
	if err != nil {
		return "", true, err
	}
	if !st.present {
		if st.nodeID, err = t.images.send(ctx, t, ref, st.sourceRef, st.sourceID); err != nil {
			return "", true, fmt.Errorf("agent: send image %s to the node: %w", ref, err)
		}
	}
	if st.labelID != st.nodeID {
		return st.labelID, true, nil
	}
	return "", true, nil
}

// wasSent reports whether the node's image is the one it got when source, an ID or a variant name, was sent.
func (d *imageDeliverer) wasSent(nodeID, ref, source, nodeImageID string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return nodeImageID != "" && d.sent[deliveryKey(nodeID, ref, source)] == nodeImageID
}

// send joins or starts the one transfer of this image to this node. A caller that runs out of time
// leaves it running for its next attempt; the last caller to cancel stops it.
func (d *imageDeliverer) send(ctx context.Context, t *GRPCTransport, ref, sourceRef, sourceID string) (string, error) {
	key := deliveryKey(t.nodeID, ref, sourceID)
	d.mu.Lock()
	f := d.flights[key]
	if f == nil {
		runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		f = &imageFlight{done: make(chan struct{}), cancel: cancel}
		d.flights[key] = f
		go d.run(runCtx, t, f, key, ref, sourceRef, sourceID)
	}
	f.waiters++
	d.mu.Unlock()

	select {
	case <-f.done:
		return f.nodeID, f.err
	case <-ctx.Done():
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	f.waiters--
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", fmt.Errorf("still in progress, the next attempt continues it: %w", ctx.Err())
	}
	if f.waiters == 0 {
		f.cancel()
		d.forget(key, f)
	}
	return "", ctx.Err()
}

// forget needs d.mu held; a newer flight under the same key is kept.
func (d *imageDeliverer) forget(key string, f *imageFlight) {
	if d.flights[key] == f {
		delete(d.flights, key)
	}
}

func (d *imageDeliverer) run(ctx context.Context, t *GRPCTransport, f *imageFlight, key, ref, sourceRef, sourceID string) {
	defer f.cancel()
	nodeID, err := d.transfer(ctx, t, ref, sourceRef, sourceID)
	d.mu.Lock()
	defer d.mu.Unlock()
	f.nodeID, f.err = nodeID, err
	if err == nil {
		d.sent[key] = nodeID
		if sourceRef != ref {
			d.sent[deliveryKey(t.nodeID, ref, sourceRef)] = nodeID
		}
	}
	d.forget(key, f)
	close(f.done)
}

func (d *imageDeliverer) transfer(ctx context.Context, t *GRPCTransport, ref, sourceRef, sourceID string) (string, error) {
	limits := d.Limits(ctx)
	if err := d.acquire(ctx); err != nil {
		return "", err
	}
	defer d.release()
	// The clock starts with the stream, so waiting for a slot does not use it up.
	ctx, cancel := context.WithTimeout(ctx, limits.Timeout)
	defer cancel()
	t.mux.slow.bulk.Add(1)
	defer t.mux.slow.bulk.Add(-1)

	src := &closableSource{source: d.Source, saved: sourceRef}
	res, err := imagemove.Transfer(ctx, src, &nodeImageStore{t: t, ref: ref, src: src, limits: limits}, imagemove.Request{Ref: ref, MaxBytes: limits.MaxBytes})
	if err != nil {
		return "", err
	}
	// The archive is read by tag, so a rebuild during the transfer could have changed what was sent.
	now, err := d.Source.InspectImageID(ctx, sourceRef)
	if err != nil {
		return "", err
	}
	if now != sourceID {
		return "", fmt.Errorf("the image %s changed on the control plane while it was sent", ref)
	}
	return res.LoadedID, nil
}

func (d *imageDeliverer) acquire(ctx context.Context) error {
	for {
		limit := max(1, d.Limits(ctx).Concurrency)
		d.mu.Lock()
		if d.active < limit {
			d.active++
			d.mu.Unlock()
			return nil
		}
		freed := d.freed
		d.mu.Unlock()
		select {
		case <-freed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (d *imageDeliverer) release() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.active--
	close(d.freed)
	d.freed = make(chan struct{})
}

// withSourceImageLabel copies labels, since the caller's spec may share its map.
func withSourceImageLabel(labels map[string]string, sourceID string) map[string]string {
	out := make(map[string]string, len(labels)+1)
	maps.Copy(out, labels)
	out[docker.SourceImageLabel] = sourceID
	return out
}

// closableSource lets the node side end a blocked read of the archive when the load fails first.
type closableSource struct {
	source ImageSource
	// saved is the local reference read; the archive names it as the one asked for.
	saved string
	rc    io.ReadCloser
	once  sync.Once
	err   error
}

func (s *closableSource) Save(ctx context.Context, ref string) (io.ReadCloser, error) {
	rc, err := s.source.SaveImage(ctx, s.saved)
	if err != nil {
		return nil, err
	}
	if s.saved != ref {
		rc = renameArchive(rc, s.saved, ref)
	}
	s.rc = rc
	return s, nil
}

func (s *closableSource) Read(p []byte) (int, error) { return s.rc.Read(p) }

func (s *closableSource) Close() error {
	s.once.Do(func() { s.err = s.rc.Close() })
	return s.err
}

// nodeImageStore is the node's image store as a transfer target.
type nodeImageStore struct {
	t      *GRPCTransport
	ref    string
	src    *closableSource
	limits ImageDeliveryLimits
}

func (n *nodeImageStore) InspectImageID(ctx context.Context, ref string) (string, error) {
	got, err := n.t.inspectImage(ctx, ref)
	return got.GetId(), err
}

func (n *nodeImageStore) InspectImageLayers(ctx context.Context, ref string) ([]string, error) {
	got, err := n.t.inspectImage(ctx, ref)
	return got.GetLayers(), err
}

func (n *nodeImageStore) LoadImage(ctx context.Context, r io.Reader) error {
	g := &gatedReader{r: r}
	err := n.t.loadImage(ctx, n.ref, g, n.limits)
	if err != nil {
		_ = n.src.Close()
	}
	// The frame pump may still be reading; the transfer inspects the reader's state next.
	g.stop()
	return err
}

// gatedReader fills whole frames, since the window counts frames, and refuses reads after stop.
type gatedReader struct {
	mu      sync.Mutex
	r       io.Reader
	stopped bool
	err     error
}

func (g *gatedReader) Read(p []byte) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped {
		return 0, errExecStreamClosed
	}
	n := 0
	for n < len(p) && g.err == nil {
		var m int
		m, g.err = g.r.Read(p[n:])
		n += m
	}
	if n > 0 {
		return n, nil
	}
	return 0, g.err
}

func (g *gatedReader) stop() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.stopped = true
}
