package orphans

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const reviewDetailTimeout = 10 * time.Second

// Errors a review decision can end in. Nothing was changed when one is returned.
var (
	ErrNotInReview       = errors.New("that container is not in the review any more, load the list again")
	ErrOnlyCopy          = errors.New("this is the only running copy of an app or database this server manages, so it is not removed here")
	ErrReviewChanged     = errors.New("the list changed since it was shown, look at it again")
	ErrReviewUndecided   = errors.New("some containers are still undecided, keep or remove each of them first")
	ErrReviewUnreachable = errors.New("some servers did not answer, so their containers were not listed; reconnect or remove those servers first")
	ErrReviewVolumes     = errors.New("the volumes on this server could not be listed, so none of them can be recorded as kept; check Docker and try again")
)

// ReviewVolume is one mount of a container in the review.
type ReviewVolume struct {
	Type   string `json:"type"`
	Source string `json:"source"`
	Target string `json:"target"`
}

// ReviewItem is one container the restored database does not know.
type ReviewItem struct {
	Name        string `json:"name"`
	ContainerID string `json:"container_id"`
	ServerID    string `json:"server_id"`
	// App or Database is the owner its name points to.
	App      string `json:"app,omitempty"`
	Database string `json:"database,omitempty"`
	// Main marks the one container that stands for its app or database.
	Main      bool       `json:"main"`
	Reason    Reason     `json:"reason"`
	Image     string     `json:"image"`
	Running   bool       `json:"running"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
	// OnlyCopy is a container that moved after the backup and runs nowhere else.
	OnlyCopy bool       `json:"only_copy,omitempty"`
	PlacedOn string     `json:"placed_on,omitempty"`
	Kept     bool       `json:"kept"`
	KeptAt   *time.Time `json:"kept_at,omitempty"`
	KeptBy   string     `json:"kept_by,omitempty"`
	// DetailsKnown is false when the server could not report ports and volumes.
	DetailsKnown bool           `json:"details_known"`
	Ports        []int          `json:"ports"`
	Volumes      []ReviewVolume `json:"volumes"`
	// VariableNames is only known for the control plane's own server. Values are never read out.
	VariableNames []string `json:"variable_names,omitempty"`
}

// Review is everything that waits for a decision after a restore.
type Review struct {
	State      HoldState    `json:"state"`
	ReviewID   string       `json:"review_id,omitempty"`
	Kind       string       `json:"kind,omitempty"`
	BackupAt   *time.Time   `json:"backup_at,omitempty"`
	RestoredAt *time.Time   `json:"restored_at,omitempty"`
	Problem    string       `json:"problem,omitempty"`
	Items      []ReviewItem `json:"items"`
	Undecided  int          `json:"undecided"`
	// Unreachable lists servers whose containers could not be read.
	Unreachable []string `json:"unreachable,omitempty"`
	// EndedMoves are moves between servers the restore ended. They need no decision here.
	EndedMoves []store.RestoreEndedMove `json:"ended_moves,omitempty"`

	scanned    []string
	volumes    []Orphan
	volumesErr string
}

// ReviewRef names one container exactly as the list showed it.
type ReviewRef struct {
	ServerID    string `json:"server_id"`
	Name        string `json:"name"`
	ContainerID string `json:"container_id"`
}

func (i ReviewItem) is(ref ReviewRef) bool {
	// ref: 9935e2092799
	return i.ServerID == ref.ServerID && i.Name == ref.Name && i.ContainerID == ref.ContainerID && ref.ContainerID != ""
}

// inReview reports whether the reaper would remove o, now or later, if nobody decided.
func inReview(o Orphan) bool {
	if o.Kind != KindContainer {
		return false
	}
	switch o.Reason {
	case ReasonServiceDeleted, ReasonDatabaseDeleted, ReasonMisplaced:
		return o.Skip != SkipTeardownPending
	}
	return false
}

// Review lists the containers the restored database does not know. It changes nothing.
func (r *Reaper) Review(ctx context.Context) (Review, error) {
	rev, err := r.review(ctx)
	if err != nil || rev.State == HoldNone {
		return rev, err
	}
	if r.EndedMoves != nil {
		if rev.EndedMoves, err = r.EndedMoves(ctx); err != nil {
			return rev, err
		}
	}
	if len(rev.Items) == 0 {
		return rev, nil
	}
	r.addDetails(ctx, &rev)
	return rev, nil
}

func (r *Reaper) review(ctx context.Context) (Review, error) {
	held := r.loadHold()
	rev := Review{State: held.state(), Items: []ReviewItem{}}
	if rev.State == HoldNone {
		return rev, nil
	}
	if held.err != nil {
		rev.Problem = held.err.Error()
	}
	if h := held.hold; h != nil {
		restored := h.RestoredAt
		rev.Kind, rev.BackupAt, rev.RestoredAt = h.Kind, h.BackupAt, &restored
	}
	rep, err := r.Scan(ctx)
	if err != nil {
		return rev, err
	}
	rev.Unreachable, rev.scanned, rev.volumesErr = rep.Unreachable, rep.scanned, rep.VolumesError
	for _, f := range rep.Findings {
		if f.Kind == KindVolume {
			rev.volumes = append(rev.volumes, f.Orphan)
		}
		if !inReview(f.Orphan) {
			continue
		}
		it := reviewItem(f.Orphan)
		if k, ok := held.kept(f.Orphan); ok {
			at := k.KeptAt
			it.Kept, it.KeptAt, it.KeptBy = true, &at, k.KeptBy
		}
		// A closed review only lists what was kept and what no review ever covered.
		if rev.State == HoldClosed && !it.Kept && f.Skip != SkipNotReviewed {
			continue
		}
		if !it.Kept {
			rev.Undecided++
		}
		rev.Items = append(rev.Items, it)
	}
	if rev.State == HoldClosed && rev.Undecided > 0 {
		rev.State = HoldOpen
	}
	sort.SliceStable(rev.Items, func(i, j int) bool {
		a, b := rev.Items[i], rev.Items[j]
		if a.ServerID != b.ServerID {
			return a.ServerID < b.ServerID
		}
		if ao, bo := a.App+a.Database, b.App+b.Database; ao != bo {
			return ao < bo
		}
		// The plain name comes before its sidecars and replicas.
		if len(a.Name) != len(b.Name) {
			return len(a.Name) < len(b.Name)
		}
		return a.Name < b.Name
	})
	for i := range rev.Items {
		it := &rev.Items[i]
		it.Main = i == 0 || rev.Items[i-1].ServerID != it.ServerID || rev.Items[i-1].App != it.App || rev.Items[i-1].Database != it.Database
	}
	rev.ReviewID = reviewID(rev)
	return rev, nil
}

func reviewItem(o Orphan) ReviewItem {
	it := ReviewItem{
		Name: o.Name, ContainerID: o.ID, ServerID: o.NodeID, Reason: o.Reason, Image: o.Image, Running: o.Running,
		CreatedAt: o.CreatedAt, OnlyCopy: o.OnlyCopy, PlacedOn: o.PlacedOn, Ports: []int{}, Volumes: []ReviewVolume{},
	}
	if app, ok := application.ParseContainerName(o.Name); ok {
		it.App = app
	} else {
		it.Database = strings.TrimPrefix(o.Name, "db-")
	}
	return it
}

// reviewID binds closing the review to the list that was shown.
func reviewID(rev Review) string {
	h := sha256.New()
	if rev.RestoredAt != nil {
		_, _ = fmt.Fprintf(h, "%s\n", rev.RestoredAt.UTC().Format(time.RFC3339Nano))
	}
	for _, it := range rev.Items {
		_, _ = fmt.Fprintf(h, "%q %q %q %s %t\n", it.ServerID, it.Name, it.ContainerID, it.Reason, it.Kept)
	}
	for _, id := range rev.Unreachable {
		_, _ = fmt.Fprintf(h, "unreachable %q\n", id)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// addDetails fills in ports, volumes and variable names. A server that cannot tell leaves DetailsKnown false.
func (r *Reaper) addDetails(ctx context.Context, rev *Review) {
	ctx, cancel := context.WithTimeout(ctx, reviewDetailTimeout)
	defer cancel()
	var names map[string][]string
	if r.EnvNames != nil {
		var err error
		if names, err = r.EnvNames(ctx); err != nil {
			r.Logger.Warn("orphans: variable names not read", slog.String("error", err.Error()))
		}
	}
	for i := range rev.Items {
		it := &rev.Items[i]
		if it.ServerID == "" {
			it.VariableNames = names[it.ContainerID]
		}
		d, ok := r.containerDetail(ctx, *it)
		if !ok {
			continue
		}
		it.DetailsKnown = true
		for _, p := range d.Ports {
			if p.ContainerPort > 0 && !slices.Contains(it.Ports, p.ContainerPort) {
				it.Ports = append(it.Ports, p.ContainerPort)
			}
		}
		for _, m := range d.Mounts {
			it.Volumes = append(it.Volumes, ReviewVolume{Type: m.Type, Source: m.Source, Target: m.Target})
		}
	}
}

func (r *Reaper) containerDetail(ctx context.Context, it ReviewItem) (docker.ContainerDetail, bool) {
	rt, err := r.Resolve(it.ServerID)
	if err != nil {
		return docker.ContainerDetail{}, false
	}
	inspector, ok := rt.(docker.ContainerDetailInspector)
	if !ok || r.InstanceID == "" {
		return docker.ContainerDetail{}, false
	}
	list, err := inspector.InspectContainerDetails(ctx, docker.DetailQuery{
		NamePrefix: it.Name, LabelKey: spec.InstanceLabelKey, LabelValue: r.InstanceID,
		IDs: []string{it.ContainerID}, SkipImageDigests: true,
	})
	if err != nil {
		r.Logger.Warn("orphans: container details not read", slog.String("name", it.Name), slog.String("error", err.Error()))
	}
	for _, d := range list {
		if d.ID == it.ContainerID {
			return d, true
		}
	}
	return docker.ContainerDetail{}, false
}

// Keep records that the named containers stay. Either all of them are recorded or none.
func (r *Reaper) Keep(ctx context.Context, refs []ReviewRef, by string) ([]ReviewItem, error) {
	rev, err := r.review(ctx)
	if err != nil {
		return nil, err
	}
	if rev.State == HoldNone {
		return nil, ErrNoHold
	}
	now := r.Now().UTC()
	items := make([]ReviewItem, 0, len(refs))
	add := make([]KeptItem, 0, len(refs))
	for _, ref := range refs {
		i := slices.IndexFunc(rev.Items, func(it ReviewItem) bool { return it.is(ref) })
		if i < 0 {
			return nil, fmt.Errorf("%s: %w", ref.Name, ErrNotInReview)
		}
		items = append(items, rev.Items[i])
		add = append(add, KeptItem{Kind: KindContainer, NodeID: ref.ServerID, Name: ref.Name, ID: ref.ContainerID, KeptAt: now, KeptBy: by})
	}
	if err := r.Hold.update(now, func(h *Hold) { h.Kept = mergeKept(h.Kept, add) }); err != nil {
		return nil, err
	}
	return items, nil
}

func mergeKept(have, add []KeptItem) []KeptItem {
	for _, k := range add {
		o := Orphan{Kind: k.Kind, NodeID: k.NodeID, Name: k.Name, ID: k.ID}
		if !slices.ContainsFunc(have, func(h KeptItem) bool { return h.matches(o) }) {
			have = append(have, k)
		}
	}
	return have
}

// RemoveReviewed deletes one container from the review, looked up again right before.
func (r *Reaper) RemoveReviewed(ctx context.Context, ref ReviewRef) (ReviewItem, error) {
	rev, err := r.review(ctx)
	if err != nil {
		return ReviewItem{}, err
	}
	if rev.State == HoldNone {
		return ReviewItem{}, ErrNoHold
	}
	i := slices.IndexFunc(rev.Items, func(it ReviewItem) bool { return it.is(ref) })
	if i < 0 {
		return ReviewItem{}, ErrNotInReview
	}
	it := rev.Items[i]
	if it.OnlyCopy {
		return it, ErrOnlyCopy
	}
	gone := Orphan{Kind: KindContainer, Name: it.Name, ID: it.ContainerID, NodeID: it.ServerID}
	if err := r.remove(ctx, gone); err != nil || !it.Kept {
		return it, err
	}
	// The decision was about this container, not about whatever gets its name later.
	return it, r.Hold.update(r.Now().UTC(), func(h *Hold) {
		h.Kept = slices.DeleteFunc(h.Kept, func(k KeptItem) bool { return k.matches(gone) })
	})
}

// Finish closes the review the caller was shown, so normal clean up starts again. Volumes no
// app uses are recorded as kept, because the list shows only containers.
func (r *Reaper) Finish(ctx context.Context, shownID, by string) (Review, error) {
	rev, err := r.review(ctx)
	switch {
	case err != nil:
		return rev, err
	case rev.State == HoldNone:
		return rev, ErrNoHold
	case shownID == "" || shownID != rev.ReviewID:
		return rev, ErrReviewChanged
	case len(rev.Unreachable) > 0:
		return rev, ErrReviewUnreachable
	case rev.volumesErr != "":
		return rev, ErrReviewVolumes
	case rev.Undecided > 0:
		return rev, ErrReviewUndecided
	}
	now := r.Now().UTC()
	kept := make([]KeptItem, 0, len(rev.volumes))
	for _, v := range rev.volumes {
		kept = append(kept, KeptItem{Kind: v.Kind, NodeID: v.NodeID, Name: v.Name, ID: v.ID, KeptAt: now, KeptBy: by})
	}
	err = r.Hold.update(now, func(h *Hold) {
		h.ClosedAt, h.ClosedBy = &now, by
		h.Kept = mergeKept(h.Kept, kept)
		for _, id := range rev.scanned {
			if !slices.Contains(h.ReviewedNodes, id) {
				h.ReviewedNodes = append(h.ReviewedNodes, id)
			}
		}
	})
	if err != nil {
		return rev, err
	}
	rev.State = HoldClosed
	return rev, nil
}
