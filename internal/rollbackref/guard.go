package rollbackref

// The Guard notices when images apps depend on vanish from a node, keeps local rollback
// pins referenced by holder containers and repairs lost pin tags.

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// Store is the persistence the Guard needs. *store.DB satisfies it.
type Store interface {
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
	ListAllRollbackPins(ctx context.Context) ([]store.RollbackPin, error)
	ListImageIntegrity(ctx context.Context) ([]store.ImageIntegrity, error)
	SaveImageIntegrity(ctx context.Context, r store.ImageIntegrity) error
	DeleteImageIntegrity(ctx context.Context, app, nodeID, ref string) error
}

// Images reads and re-tags images on the control plane's own node.
type Images interface {
	InspectImageID(ctx context.Context, ref string) (string, error)
	TagImage(ctx context.Context, source, target string) error
}

// RemoteTags lists the tags under repo on another node.
type RemoteTags func(ctx context.Context, nodeID, repo string) ([]string, error)

// Guard runs the integrity pass and owns holder containers. Holders, Remote and HoldersOn are optional.
type Guard struct {
	Store       Store
	Images      Images
	Holders     docker.ImageHolders
	Remote      RemoteTags
	Namespace   string
	LocalNodeID string
	HoldersOn   func(ctx context.Context) bool
	Logger      *slog.Logger
	Now         func() time.Time

	mu sync.Mutex
}

// Report is what one pass saw and did.
type Report struct {
	Rows     []store.ImageIntegrity
	Repaired []store.ImageIntegrity
	// NewLosses are missing images nobody was told about yet.
	NewLosses []store.ImageIntegrity
	// Unchecked counts images that could not be read; their last known state is kept.
	Unchecked      int
	HoldersCreated int
	HoldersRemoved int
}

type target struct {
	app, nodeID, ref string
	pin              *store.RollbackPin
}

type key struct{ app, nodeID, ref string }

func (g *Guard) now() time.Time {
	// ref: 14a6dfb1195b
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

func (g *Guard) logger() *slog.Logger {
	if g.Logger != nil {
		return g.Logger
	}
	return slog.Default()
}

func (g *Guard) nodeKey(nodeID string) string {
	if nodeID == g.LocalNodeID {
		return ""
	}
	return nodeID
}

func (g *Guard) targets(ctx context.Context) ([]target, error) {
	services, err := g.Store.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("rollbackref: list apps: %w", err)
	}
	pins, err := g.Store.ListAllRollbackPins(ctx)
	if err != nil {
		return nil, fmt.Errorf("rollbackref: %w", err)
	}
	apps := make(map[string]bool, len(services))
	for _, s := range services {
		apps[s.Name] = true
	}
	seen := map[key]bool{}
	var out []target
	add := func(t target) {
		k := key{t.app, t.nodeID, t.ref}
		if t.ref != "" && !seen[k] {
			seen[k] = true
			out = append(out, t)
		}
	}
	// Pins first: an app rolled back onto its pin tag is tracked as that pin.
	for i := range pins {
		if apps[pins[i].ServiceName] {
			add(target{app: pins[i].ServiceName, ref: pins[i].PinRef, pin: &pins[i]})
		}
	}
	for _, s := range services {
		add(target{app: s.Name, nodeID: g.nodeKey(s.NodeID), ref: s.Image})
	}
	return out, nil
}

type observation struct {
	present, repaired bool
	imageID           string
}

// observe reads one local target; ok false means it could not be read.
func (g *Guard) observe(ctx context.Context, t target, repair bool) (observation, bool) {
	id, err := g.Images.InspectImageID(ctx, t.ref)
	if err != nil {
		g.logger().Warn("rollbackref: inspect failed", slog.String("app", t.app), slog.String("ref", t.ref), slog.String("error", err.Error()))
		return observation{}, false
	}
	if t.pin == nil {
		return observation{present: id != "", imageID: id}, true
	}
	if id != "" && (t.pin.ImageID == "" || id == t.pin.ImageID) {
		return observation{present: true, imageID: id}, true
	}
	if !repair || t.pin.ImageID == "" {
		return observation{imageID: t.pin.ImageID}, true
	}
	repaired, err := Retag(ctx, g.Images, *t.pin)
	if err != nil {
		g.logger().Warn("rollbackref: re-tag failed", slog.String("app", t.app), slog.String("ref", t.ref), slog.String("error", err.Error()))
		return observation{}, false
	}
	return observation{present: repaired, repaired: repaired, imageID: t.pin.ImageID}, true
}

// Retag points a pin's tag back at its recorded image ID, false when that content is gone too.
func Retag(ctx context.Context, images Images, pin store.RollbackPin) (bool, error) {
	if pin.ImageID == "" {
		return false, nil
	}
	id, err := images.InspectImageID(ctx, pin.ImageID)
	if err != nil {
		return false, fmt.Errorf("rollbackref: inspect %q: %w", pin.ImageID, err)
	}
	if id == "" {
		return false, nil
	}
	if err := images.TagImage(ctx, pin.ImageID, pin.PinRef); err != nil {
		return false, fmt.Errorf("rollbackref: %w", err)
	}
	return true, nil
}

// splitRef separates a tagged reference into repository and tag.
func splitRef(ref string) (repo, tag string) {
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		return ref[:i], ref[i+1:]
	}
	return ref, "latest"
}

func (g *Guard) observeRemote(ctx context.Context, t target) (observation, bool) {
	// A digest reference cannot be answered from a tag listing.
	if g.Remote == nil || strings.Contains(t.ref, "@") {
		return observation{}, false
	}
	repo, tag := splitRef(t.ref)
	tags, err := g.Remote(ctx, t.nodeID, repo)
	if err != nil {
		return observation{}, false
	}
	return observation{present: slices.Contains(tags, repo+":"+tag)}, true
}

type remoteResult struct {
	obs observation
	ok  bool
}

// observeRemotes reads other nodes before mu is taken, so a hung node cannot block an app delete.
func (g *Guard) observeRemotes(ctx context.Context) (map[key]remoteResult, error) {
	targets, err := g.targets(ctx)
	if err != nil {
		return nil, err
	}
	out := map[key]remoteResult{}
	for _, t := range targets {
		if t.nodeID == "" {
			continue
		}
		obs, ok := g.observeRemote(ctx, t)
		out[key{t.app, t.nodeID, t.ref}] = remoteResult{obs, ok}
	}
	return out, nil
}

// Check compares every tracked image with its node and stores the result. With repair,
// a pin whose content is still present is re-tagged. Holders are synced afterwards.
func (g *Guard) Check(ctx context.Context, repair bool) (Report, error) {
	var rep Report
	remote, err := g.observeRemotes(ctx)
	if err != nil {
		return rep, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	targets, err := g.targets(ctx)
	if err != nil {
		return rep, err
	}
	rows, err := g.Store.ListImageIntegrity(ctx)
	if err != nil {
		return rep, fmt.Errorf("rollbackref: %w", err)
	}
	prior := make(map[key]store.ImageIntegrity, len(rows))
	for _, r := range rows {
		prior[key{r.App, r.NodeID, r.Ref}] = r
	}
	now := g.now()
	tracked := map[key]bool{}
	for _, t := range targets {
		k := key{t.app, t.nodeID, t.ref}
		tracked[k] = true
		old, had := prior[k]
		var obs observation
		var ok bool
		if t.nodeID == "" {
			obs, ok = g.observe(ctx, t, repair)
		} else {
			r := remote[k]
			obs, ok = r.obs, r.ok
		}
		if !ok {
			rep.Unchecked++
			if had {
				rep.add(old)
			}
			continue
		}
		// An app image never seen here may simply not be pulled yet; a pin was tagged here.
		if !obs.present && !had && t.pin == nil {
			continue
		}
		row := store.ImageIntegrity{App: t.app, NodeID: t.nodeID, Ref: t.ref, ImageID: obs.imageID, State: store.ImageStatePresent, CheckedAt: now}
		if t.pin != nil {
			row.DeployID = t.pin.DeployAttemptID
		}
		if !obs.present {
			row.State, row.FirstMissingAt = store.ImageStateMissing, now
			if row.ImageID == "" {
				row.ImageID = old.ImageID
			}
			if old.State == store.ImageStateMissing {
				row.FirstMissingAt, row.NotifiedAt = old.FirstMissingAt, old.NotifiedAt
			}
		}
		if err := g.Store.SaveImageIntegrity(ctx, row); err != nil {
			return rep, fmt.Errorf("rollbackref: %w", err)
		}
		if obs.repaired {
			rep.Repaired = append(rep.Repaired, row)
		}
		rep.add(row)
	}
	for k := range prior {
		if tracked[k] {
			continue
		}
		if err := g.Store.DeleteImageIntegrity(ctx, k.app, k.nodeID, k.ref); err != nil {
			return rep, fmt.Errorf("rollbackref: %w", err)
		}
	}
	rep.HoldersCreated, rep.HoldersRemoved, err = g.syncHolders(ctx)
	return rep, err
}

func (r *Report) add(row store.ImageIntegrity) {
	r.Rows = append(r.Rows, row)
	if row.State == store.ImageStateMissing && row.NotifiedAt.IsZero() {
		r.NewLosses = append(r.NewLosses, row)
	}
}

// MarkNotified records that the owner was told about these losses.
func (g *Guard) MarkNotified(ctx context.Context, rows []store.ImageIntegrity) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	for _, r := range rows {
		r.NotifiedAt = now
		if err := g.Store.SaveImageIntegrity(ctx, r); err != nil {
			return fmt.Errorf("rollbackref: %w", err)
		}
	}
	return nil
}
