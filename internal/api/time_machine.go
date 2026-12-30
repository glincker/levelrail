package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	timeMachinePath = "/api/v1/time-machine"
	// Bounds on what one point keeps about its causes and changes.
	timeMachineCauseMax  = 50
	timeMachineChangeMax = 50
)

// timeMachineStore is the optional store surface behind the time machine.
type timeMachineStore interface {
	AddServerSnapshot(ctx context.Context, s store.ServerSnapshot) (int64, error)
	ListServerSnapshots(ctx context.Context, before int64, until time.Time, limit int) ([]store.ServerSnapshot, error)
	GetServerSnapshot(ctx context.Context, id int64) (store.ServerSnapshot, error)
	LatestServerSnapshot(ctx context.Context) (store.ServerSnapshot, error)
	UpdateServerSnapshot(ctx context.Context, id int64, label *string, pinned *bool) error
	PruneServerSnapshots(ctx context.Context, cutoff time.Time, keepMax int) error
}

func (rt *Router) snapshots() timeMachineStore {
	// ref: 62bf9af4b623
	s, _ := rt.apps.(timeMachineStore)
	return s
}

type snapshotCause struct {
	Actor  string `json:"actor"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Count  int    `json:"count"`
}

type snapshotChangeItem struct {
	Op   string   `json:"op"`
	Kind iac.Kind `json:"kind"`
	Name string   `json:"name"`
}

type snapshotChanges struct {
	Added   int                  `json:"added"`
	Changed int                  `json:"changed"`
	Removed int                  `json:"removed"`
	Items   []snapshotChangeItem `json:"items"`
}

// timeMachineState holds what changed since the last point.
type timeMachineState struct {
	// capture serializes captures, so two can never store the same state twice.
	capture sync.Mutex
	mu      sync.Mutex
	causes  []snapshotCause
	dirty   chan struct{}
	failure *snapshotFailure
}

// snapshotFailure is why the latest capture stored nothing.
type snapshotFailure struct {
	At      string `json:"at"`
	Message string `json:"message"`
}

func (s *timeMachineState) setFailure(f *snapshotFailure) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failure = f
}

func (s *timeMachineState) lastFailure() *snapshotFailure {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failure
}

// noteCapture records or clears the failure; a caller who went away is neither.
func (s *timeMachineState) noteCapture(ctx context.Context, err error) {
	if err == nil {
		s.setFailure(nil)
		return
	}
	if ctx.Err() != nil {
		return
	}
	msg := "the current state could not be recorded"
	var read *iac.ReadError
	if errors.As(err, &read) {
		msg = read.Short()
	}
	s.setFailure(&snapshotFailure{At: time.Now().UTC().Format(time.RFC3339), Message: msg})
}

// nextRetryPause doubles the pause from base and never passes limit.
func nextRetryPause(prev, base, limit time.Duration) time.Duration {
	return min(max(base, 2*prev), limit)
}

func (s *timeMachineState) signal() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dirty == nil {
		s.dirty = make(chan struct{}, 1)
	}
	return s.dirty
}

// add records causes and wakes the worker without ever blocking.
func (s *timeMachineState) add(causes ...snapshotCause) {
	ch := s.signal()
	s.mu.Lock()
	for _, c := range causes {
		s.merge(c)
	}
	s.mu.Unlock()
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (s *timeMachineState) merge(c snapshotCause) {
	for i := range s.causes {
		if have := &s.causes[i]; have.Actor == c.Actor && have.Method == c.Method && have.Path == c.Path {
			have.Count += c.Count
			return
		}
	}
	if len(s.causes) < timeMachineCauseMax {
		s.causes = append(s.causes, c)
	}
}

func (s *timeMachineState) drain() []snapshotCause {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.causes
	s.causes = nil
	return out
}

// putBack keeps causes for the next try without waking the worker.
func (s *timeMachineState) putBack(causes []snapshotCause) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range causes {
		s.merge(c)
	}
}

func timeMachineActor(actorType, actorName string) string {
	if actorType == store.PrincipalTypeToken {
		return "token:" + actorName
	}
	return actorName
}

// markTimeMachineDirty is the audit hook: it only notes that something may have changed.
func (rt *Router) markTimeMachineDirty(r *http.Request, actorType, actorName string, status int) {
	if status >= http.StatusMultipleChoices || r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return
	}
	path := auditRequestPath(r.URL.Path)
	// Saving, labelling and planning change nothing; only a restore does.
	if strings.HasPrefix(path, timeMachinePath) && !strings.HasSuffix(path, "/restore") {
		return
	}
	rt.timeMachine.add(snapshotCause{Actor: timeMachineActor(actorType, actorName), Method: r.Method, Path: path, Count: 1})
}

func (rt *Router) timeMachineEnabled(ctx context.Context) bool {
	return rt.runtimeSettings.Bool(ctx, runtimesettings.KeyTimeMachineEnabled)
}

// StartTimeMachine runs the capture worker until ctx ends. It checks once at
// start, so a change made right before a restart is still recorded.
func (rt *Router) StartTimeMachine(ctx context.Context) {
	if rt.snapshots() == nil {
		return
	}
	changed := rt.timeMachine.signal()
	rt.timeMachine.add(snapshotCause{Actor: "server start", Count: 1})
	go func() {
		var retry <-chan time.Time
		var pause time.Duration
		for {
			select {
			case <-ctx.Done():
				return
			case <-retry:
			case <-changed:
				// A fixed wait from the first change, so constant writes cannot postpone the point for ever.
				select {
				case <-ctx.Done():
					return
				case <-time.After(rt.timeMachineSeconds(ctx, runtimesettings.KeyTimeMachineSettleSecs)):
				}
				// Changes during the wait are part of this capture.
				select {
				case <-changed:
				default:
				}
			}
			retry = nil
			if !rt.timeMachineEnabled(ctx) {
				rt.timeMachine.drain()
				rt.timeMachine.setFailure(nil)
				pause = 0
				continue
			}
			if _, err := rt.takeSnapshot(ctx, snapshotRequest{}); err != nil && ctx.Err() == nil {
				pause = nextRetryPause(pause, rt.timeMachineSeconds(ctx, runtimesettings.KeyTimeMachineSettleSecs), rt.timeMachineSeconds(ctx, runtimesettings.KeyTimeMachineRetryMax))
				retry = time.After(pause)
				rt.logger.Warn("api: time machine: capture failed", slog.String("error", err.Error()), slog.Duration("retry_in", pause))
				continue
			}
			pause = 0
		}
	}()
}

func (rt *Router) timeMachineSeconds(ctx context.Context, key string) time.Duration {
	return time.Duration(rt.runtimeSettings.Int(ctx, key)) * time.Second
}

// serverState is one read of everything the export can see.
type serverState struct {
	files      []iac.ExportFile
	unreadable []iac.Kind
	warnings   []string
}

// readServerState exports with the read only drift identity, never anything wider.
func (rt *Router) readServerState(ctx context.Context) (serverState, error) {
	doer, err := rt.iacDriftDoer(ctx)
	if err != nil {
		return serverState{}, fmt.Errorf("time machine: read access: %w", err)
	}
	tracked := &iac.TrackedDoer{Doer: doer}
	out, err := iac.Export(ctx, tracked, iac.ExportOptions{IncludeEnvValues: false})
	if err != nil {
		if _, _, read := tracked.Result(); read != nil {
			err = read
		}
		return serverState{}, fmt.Errorf("time machine: export: %w", err)
	}
	unreadable, denied, err := tracked.Result()
	if err != nil {
		return serverState{}, fmt.Errorf("time machine: export is partial: %w", err)
	}
	st := serverState{files: out.Files, unreadable: unreadable, warnings: append([]string{}, out.Warnings...)}
	// A DNS provider that did not answer only shows as a warning.
	if slices.ContainsFunc(out.Warnings, func(w string) bool { return strings.HasPrefix(w, "DNS zones are not exported") }) &&
		!slices.Contains(st.unreadable, iac.KindDNSZone) {
		st.unreadable = append(st.unreadable, iac.KindDNSZone)
	}
	for _, k := range denied {
		st.warnings = append(st.warnings, couldNotRead(k))
	}
	// The exporter's own line would say the same about destinations a second time.
	if slices.Contains(denied, iac.KindExportDestination) {
		st.warnings = slices.DeleteFunc(st.warnings, func(w string) bool { return strings.HasPrefix(w, "export destinations are not exported") })
	}
	return st, nil
}

func couldNotRead(k iac.Kind) string { return string(k) + " could not be read" }

func kindSet(lists ...[]iac.Kind) map[iac.Kind]bool {
	out := map[iac.Kind]bool{}
	for _, l := range lists {
		for _, k := range l {
			out[k] = true
		}
	}
	return out
}

func snapshotFiles(row store.ServerSnapshot) ([]iac.ExportFile, []iac.Kind, error) {
	files, err := iac.UnpackFiles(row.Doc)
	if err != nil {
		return nil, nil, err
	}
	var unreadable []iac.Kind
	if err := json.Unmarshal([]byte(row.Unreadable), &unreadable); err != nil {
		return nil, nil, fmt.Errorf("time machine: point %d: %w", row.ID, err)
	}
	return files, unreadable, nil
}

type snapshotRequest struct {
	label  string
	pinned bool
	// force stores a point even when nothing changed.
	force  bool
	causes []snapshotCause
}

// takeSnapshot reads the state and stores it when it differs from the newest
// point. A failed or partial read stores nothing.
func (rt *Router) takeSnapshot(ctx context.Context, req snapshotRequest) (row store.ServerSnapshot, err error) {
	ts := rt.snapshots()
	if ts == nil {
		return row, errors.New("time machine: no store")
	}
	rt.timeMachine.capture.Lock()
	defer rt.timeMachine.capture.Unlock()
	pending := rt.timeMachine.drain()
	defer func() {
		rt.timeMachine.noteCapture(ctx, err)
		if err != nil {
			rt.timeMachine.putBack(pending)
		}
	}()
	cur, err := rt.readServerState(ctx)
	if err != nil {
		return row, err
	}
	latest, err := ts.LatestServerSnapshot(ctx)
	first := errors.Is(err, store.ErrServerSnapshotNotFound)
	if err != nil && !first {
		return row, err
	}
	hash := iac.FilesHash(cur.files, cur.unreadable)
	if !first && !req.force && latest.Hash == hash {
		return latest, nil
	}
	var prevFiles []iac.ExportFile
	var prevUnreadable []iac.Kind
	if !first {
		if prevFiles, prevUnreadable, err = snapshotFiles(latest); err != nil {
			return row, err
		}
	}
	diff, err := iac.DiffFiles(prevFiles, cur.files, kindSet(prevUnreadable, cur.unreadable))
	if err != nil {
		return row, err
	}
	refs, err := iac.SnapshotRefs(cur.files)
	if err != nil {
		return row, err
	}
	counts := map[iac.Kind]int{}
	for _, ref := range refs {
		counts[ref.Kind]++
	}
	changes := snapshotChanges{Items: []snapshotChangeItem{}}
	for _, d := range diff {
		switch d.Op {
		case iac.DiffAdded:
			changes.Added++
		case iac.DiffRemoved:
			changes.Removed++
		default:
			changes.Changed++
		}
		if len(changes.Items) < timeMachineChangeMax {
			changes.Items = append(changes.Items, snapshotChangeItem{Op: d.Op, Kind: d.Kind, Name: d.Name})
		}
	}
	causes := append(append([]snapshotCause{}, req.causes...), pending...)
	row = store.ServerSnapshot{At: time.Now(), Hash: hash, Label: req.label, Pinned: req.pinned}
	if row.Doc, err = iac.PackFiles(cur.files); err != nil {
		return row, err
	}
	for dst, v := range map[*string]any{&row.Causes: causes, &row.Counts: counts, &row.Changes: changes, &row.Warnings: cur.warnings, &row.Unreadable: cur.unreadable} {
		raw, merr := json.Marshal(v)
		if merr != nil {
			return row, fmt.Errorf("time machine: encode point: %w", merr)
		}
		*dst = string(raw)
	}
	if row.ID, err = ts.AddServerSnapshot(ctx, row); err != nil {
		return row, err
	}
	days := rt.runtimeSettings.Int(ctx, runtimesettings.KeyTimeMachineKeepDays)
	keep := rt.runtimeSettings.Int(ctx, runtimesettings.KeyTimeMachineKeepMax)
	if perr := ts.PruneServerSnapshots(ctx, row.At.AddDate(0, 0, -days), keep); perr != nil {
		rt.logger.Warn("api: time machine: prune failed", slog.String("error", perr.Error()))
	}
	return row, nil
}
