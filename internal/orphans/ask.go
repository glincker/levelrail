package orphans

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

const (
	heldLateServer = "a server that joined after the review brought containers nobody looked at, so nothing is removed until somebody reviews them"
	heldNotScanned = "the servers were not looked at yet since the last start, so nothing is removed until they were"
	heldNotChecked = "it could not be checked whether a restore still waits for a review, so nothing is removed"
)

// scanRetryPause keeps a row of refused saves from scanning every server each time.
const scanRetryPause = 10 * time.Second

var (
	errDockerNotListed = fmt.Errorf("the containers or volumes on this server could not be listed, check that Docker is running, then try again: %w", docker.ErrDaemonUnresponsive)
	errNotLookedAt     = errors.New("the servers could not be looked at since the restore, try again in a moment")
)

// Answer is what everything that removes something asks first.
type Answer struct {
	// Held says why nothing may be removed, empty when removal is allowed.
	Held string
	kept []KeptItem
}

// Kept lists the names somebody decided to keep, on any server. They stay after the review is closed.
func (a Answer) Kept(kind Kind) []string {
	// ref: 1ed296dba37b
	var names []string
	for _, k := range a.kept {
		if k.Kind == kind && !slices.Contains(names, k.Name) {
			names = append(names, k.Name)
		}
	}
	return names
}

// Ask reads the marker and what the last scan found, without contacting a server. A nil Reaper holds nothing.
func (r *Reaper) Ask() Answer {
	if r == nil {
		return Answer{}
	}
	v := r.loadHold()
	a := Answer{Held: v.halted()}
	if v.hold != nil {
		a.kept = v.hold.Kept
	}
	if v.state() == HoldClosed {
		switch {
		case !r.seen.Load().scanned():
			a.Held = heldNotScanned
		case r.lateServer.Load():
			a.Held = heldLateServer
		}
	}
	return a
}

// AskNow is Ask after looking at every server, so it agrees with the review page. Without a closed
// review there is nothing more to learn and no server is contacted.
func (r *Reaper) AskNow(ctx context.Context) Answer {
	if r == nil {
		return Answer{}
	}
	if r.loadHold().state() == HoldClosed {
		if _, err := r.Scan(ctx); err != nil {
			r.Logger.Warn("orphans: servers not checked before a removal", slog.String("error", err.Error()))
			a := r.Ask()
			a.Held = heldNotChecked
			return a
		}
	}
	return r.Ask()
}

// HeldOnStart is Held for a caller that asks before the first scan and does not ask again: it runs that scan.
func (r *Reaper) HeldOnStart(ctx context.Context) string {
	if why := r.Held(); why == "" {
		return ""
	}
	return r.AskNow(ctx).Held
}

// Held is the reason of Ask on its own, for callers that only need to know whether to stop.
func (r *Reaper) Held() string { return r.Ask().Held }

type unknownKey struct {
	kind Kind
	name string
}

// unknownNames is what the last finished scan saw that the database does not know.
type unknownNames struct {
	names map[unknownKey]bool
	// finished is false while every scan since the start failed.
	finished bool
	// complete is false when this server's containers or volumes could not be listed.
	complete bool
	// failedAt is when a scan for a new name last learned too little.
	failedAt time.Time
}

func (u *unknownNames) scanned() bool { return u != nil && u.finished }

// noteScan keeps what a finished scan saw. Names on a server that did not answer stay from the scan before.
func (r *Reaper) noteScan(rep Report, state HoldState) {
	if state == HoldNone {
		return
	}
	u := unknownNames{names: map[unknownKey]bool{}, finished: true, complete: rep.VolumesError == "" && !slices.Contains(rep.Unreachable, "")}
	if prev := r.seen.Load(); prev != nil && len(rep.Unreachable) > 0 {
		for k := range prev.names {
			u.names[k] = true
		}
	}
	for _, f := range rep.Findings {
		if f.Kind == KindVolume || inReview(f.Orphan) {
			u.names[unknownKey{f.Kind, f.Name}] = true
		}
	}
	r.seen.Store(&u)
}

// namesSeen is what the last scan saw, after a new one when that did not cover this server.
func (r *Reaper) namesSeen(ctx context.Context) *unknownNames {
	seen := r.seen.Load()
	if seen != nil {
		if since := r.Now().Sub(seen.failedAt); seen.complete || (since >= 0 && since < scanRetryPause) {
			return seen
		}
	}
	if _, err := r.Scan(ctx); err != nil {
		r.Logger.Warn("orphans: servers not checked before a new name", slog.String("error", err.Error()))
	}
	seen = r.seen.Load()
	// A caller that went away says nothing about the servers.
	if ctx.Err() != nil || (seen != nil && seen.complete) {
		return seen
	}
	failed := unknownNames{}
	if seen != nil {
		failed = *seen
	}
	failed.failedAt = r.Now()
	r.seen.CompareAndSwap(seen, &failed)
	return r.seen.Load()
}

// HeldName reports whether a container or a volume with the name of a new app, database or volume is held after a
// restore. While a review is open and this server could not be looked at, both are assumed.
func (r *Reaper) HeldName(ctx context.Context, own store.NameKind, name string) (container, volume bool) {
	container, volume, _ = r.heldName(ctx, own, name)
	return container, volume
}

// heldName is HeldName with the reason when both are only assumed.
func (r *Reaper) heldName(ctx context.Context, own store.NameKind, name string) (container, volume bool, unchecked error) {
	if r == nil {
		return false, false, nil
	}
	v := r.loadHold()
	if v.state() == HoldNone {
		return false, false, nil
	}
	note := func(kind Kind, resource string) {
		if holdsName(kind, resource, own, name) {
			container, volume = container || kind == KindContainer, volume || kind == KindVolume
		}
	}
	if v.hold != nil {
		for _, k := range v.hold.Kept {
			note(k.Kind, k.Name)
		}
	}
	if v.state() == HoldClosed && !r.lateServer.Load() {
		return container, volume, nil
	}
	seen := r.namesSeen(ctx)
	switch {
	case !seen.scanned():
		return true, true, errNotLookedAt
	case !seen.complete:
		return true, true, errDockerNotListed
	}
	for k := range seen.names {
		note(k.kind, k.name)
	}
	return container, volume, nil
}

// holdsName reports whether an app, database or volume called name would take over resource.
func holdsName(kind Kind, resource string, own store.NameKind, name string) bool {
	switch {
	case own == store.NameKindApp && kind == KindContainer:
		app, ok := application.ParseContainerName(resource)
		return ok && app == name
	case own == store.NameKindApp && kind == KindVolume:
		return strings.HasPrefix(resource, store.ServiceVolumeName(name, ""))
	case own == store.NameKindDatabase && kind == KindContainer:
		return resource == "db-"+name
	case own == store.NameKindDatabase && kind == KindVolume:
		return slices.Contains(databaseVolumeNames(name), resource)
	case own == store.NameKindVolume:
		return kind == KindVolume && resource == name
	}
	return false
}

// CheckNewName is a store.NewNameGuard: nothing new takes over what is held after a restore.
func (r *Reaper) CheckNewName(ctx context.Context, name string, own store.NameKind) error {
	container, volume, unchecked := r.heldName(ctx, own, name)
	if unchecked != nil {
		return fmt.Errorf("%w: %q: %w", store.ErrNameNotChecked, name, unchecked)
	}
	if container || volume {
		return fmt.Errorf("%w: %q", store.ErrNameInUseOnServer, name)
	}
	return nil
}
