package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
)

// Env names and defaults for v2 watch streams.
const (
	envWatchBuffer           = "APP_WATCH_BUFFER"
	envWatchMaxStreams       = "APP_WATCH_MAX_STREAMS"
	envWatchBookmarkInterval = "APP_WATCH_BOOKMARK_INTERVAL"
	envWatchPollInterval     = "APP_WATCH_POLL_INTERVAL"
	envWatchWriteTimeout     = "APP_WATCH_WRITE_TIMEOUT"

	v2EventBookmark = "BOOKMARK"
	v2EventError    = "ERROR"
	v2ReasonExpired = "Expired"
	v2ReasonSlow    = "TooSlow"
)

type v2WatchConfig struct {
	Buffer           int
	MaxStreams       int
	BookmarkInterval time.Duration
	PollInterval     time.Duration
	WriteTimeout     time.Duration
}

func v2WatchConfigFromEnv() v2WatchConfig {
	c := v2WatchConfig{Buffer: 256, MaxStreams: 64, BookmarkInterval: 30 * time.Second, PollInterval: time.Second, WriteTimeout: 10 * time.Second}
	if n, err := strconv.Atoi(os.Getenv(envWatchBuffer)); err == nil && n > 0 {
		c.Buffer = n
	}
	if n, err := strconv.Atoi(os.Getenv(envWatchMaxStreams)); err == nil && n > 0 {
		c.MaxStreams = n
	}
	for env, dst := range map[string]*time.Duration{
		envWatchBookmarkInterval: &c.BookmarkInterval,
		envWatchPollInterval:     &c.PollInterval,
		envWatchWriteTimeout:     &c.WriteTimeout,
	} {
		if d, err := time.ParseDuration(os.Getenv(env)); err == nil && d > 0 {
			*dst = d
		}
	}
	return c
}

func isV2Watch(r *http.Request) bool {
	v := r.URL.Query().Get("watch")
	return v == "true" || v == "1"
}

type v2Event struct {
	Type   string `json:"type"`
	Object any    `json:"object"`
}

type v2Status struct {
	Code            int    `json:"code"`
	Reason          string `json:"reason"`
	Message         string `json:"message"`
	ResourceVersion string `json:"resourceVersion,omitempty"`
}

type v2Stream struct {
	w  http.ResponseWriter
	rc *http.ResponseController
	to time.Duration
}

func (st v2Stream) send(ev v2Event, id int64) error {
	data, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("marshal watch event: %w", err)
	}
	_ = st.rc.SetWriteDeadline(time.Now().Add(st.to))
	if id > 0 {
		_, err = fmt.Fprintf(st.w, "event: %s\nid: %d\ndata: %s\n\n", ev.Type, id, data)
	} else {
		_, err = fmt.Fprintf(st.w, "event: %s\ndata: %s\n\n", ev.Type, data)
	}
	if err != nil {
		return fmt.Errorf("write watch event: %w", err)
	}
	if err := st.rc.Flush(); err != nil {
		return fmt.Errorf("flush watch event: %w", err)
	}
	return nil
}

func v2ExpiredMessage(from int64) string {
	return fmt.Sprintf("resourceVersion %d is older than the retained change history; list again and watch from the list's metadata.resourceVersion", from)
}

// handleWatch streams changes after resourceVersion over SSE. Events are
// filtered per object with the caller's v1 read check, and a consumer that
// falls more than one buffer behind is dropped instead of slowing the log.
func (s *v2Server) handleWatch(kind string, w http.ResponseWriter, r *http.Request) {
	if kind != v2PathApps {
		writeError(w, http.StatusBadRequest, "watch is supported for apps only; list "+kind+" instead")
		return
	}
	sel, err := parseV2Selector(r.URL.Query().Get("labelSelector"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	s.ensureBackfill(ctx)
	from, err := s.changes.CurrentResourceVersion(ctx)
	if err != nil {
		s.rt.internalError(w, "api: v2 watch: current version", err)
		return
	}
	if raw := r.URL.Query().Get("resourceVersion"); raw != "" {
		if from, err = strconv.ParseInt(raw, 10, 64); err != nil || from < 0 {
			writeError(w, http.StatusBadRequest, "resourceVersion must be a non-negative integer")
			return
		}
	}
	if _, err := s.changes.ResourceChangesSince(ctx, store.ResourceKindApp, from, 1); errors.Is(err, store.ErrResourceVersionCompacted) {
		writeJSON(w, http.StatusGone, v2Status{Code: http.StatusGone, Reason: v2ReasonExpired, Message: v2ExpiredMessage(from)})
		return
	} else if err != nil {
		s.rt.internalError(w, "api: v2 watch: probe", err)
		return
	}
	select {
	case s.streams <- struct{}{}:
		defer func() { <-s.streams }()
	default:
		writeError(w, http.StatusTooManyRequests, "too many watch streams open; retry later")
		return
	}
	access, err := s.watchAccess(r, nil)
	if err != nil {
		s.rt.internalError(w, "api: v2 watch: resolve caller", err)
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := s.rt.watchAuthorization(r, AbilityRead, func(*http.Request) string { return v2PathApps }, cancel)
	defer stop()

	defer footprint.Stream(r.Context(), "stream:v2 watch")()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	st := v2Stream{w: w, rc: http.NewResponseController(w), to: s.cfg.WriteTimeout}
	if err := st.rc.Flush(); err != nil {
		return
	}
	s.streamApps(r.WithContext(ctx), st, from, sel, access)
}

// v2WatchAccess is what the caller may read as of one batch of changes. scope is nil for the project worker.
type v2WatchAccess struct {
	canRead func(string) bool
	scope   *resourceScope
	// project answers for the project a change was made in; nil when no team scope applies.
	project func(id string) bool
	// carried names apps that are gone but whose DELETED event is still to come.
	carried map[string]bool
}

// carryGone keeps the owner and environment prev knew for apps that no longer exist. A live app always uses its
// current ones, also when it has lost its environment.
func (s *v2Server) carryGone(ctx context.Context, prev, next *v2WatchAccess) error {
	if prev == nil || prev.scope == nil {
		return nil
	}
	live := next.scope.appOwner
	if live == nil {
		db := s.rt.teamDB()
		if db == nil || next.scope.appEnv == nil || len(prev.scope.appEnv) == 0 {
			return nil
		}
		var err error
		if live, err = db.OwnersOfApps(ctx); err != nil {
			return fmt.Errorf("load live apps: %w", err)
		}
	}
	next.carried = map[string]bool{}
	for app, env := range prev.scope.appEnv {
		if live[app] == nil && next.scope.appEnv != nil {
			next.scope.appEnv[app] = env
			next.carried[app] = true
		}
	}
	if next.scope.appOwner == nil {
		return nil
	}
	for app, owner := range prev.scope.appOwner {
		if live[app] == nil {
			next.scope.appOwner[app] = owner
			next.carried[app] = true
		}
	}
	return nil
}

// deleted drops what was carried for app, so a later app of the same name is judged on its own owner.
func (a *v2WatchAccess) deleted(app string) {
	if a.carried[app] {
		delete(a.scope.appOwner, app)
		delete(a.scope.appEnv, app)
		delete(a.carried, app)
	}
}

// watchAccess resolves the caller afresh, past any memo. Call it after the batch was read, so every live app in it
// has an owner row.
func (s *v2Server) watchAccess(r *http.Request, prev *v2WatchAccess) (*v2WatchAccess, error) {
	r = freshCaller(r)
	if _, ok := systemCallerFrom(r.Context()); ok {
		canRead, _, err := s.rt.callerAppVisibility(r)
		return &v2WatchAccess{canRead: canRead}, err
	}
	abilities, policies, scope, err := s.rt.callerScope(r)
	if err != nil {
		return nil, err
	}
	next := &v2WatchAccess{scope: scope}
	if err := s.carryGone(r.Context(), prev, next); err != nil {
		return nil, err
	}
	if next.project, err = s.changeProjectAccess(r.Context(), scope); err != nil {
		return nil, err
	}
	next.canRead = ownedAppsOnly(scope, s.rt.authorizeAppAccess(r.Context(), abilities, policies, scope, AbilityRead))
	return next, nil
}

// changeProjectAccess reports which projects the team scope reaches. No project means the default team.
func (s *v2Server) changeProjectAccess(ctx context.Context, scope *resourceScope) (func(string) bool, error) {
	db := s.rt.teamDB()
	if scope.teams == nil || db == nil {
		return nil, nil
	}
	teams, err := db.ProjectTeams(ctx)
	if err != nil {
		return nil, fmt.Errorf("load project teams: %w", err)
	}
	return func(id string) bool {
		owner := store.ResourceOwner{TeamID: store.DefaultTeamID, ProjectID: id}
		if id != "" {
			team, ok := teams[id]
			if !ok {
				return false
			}
			owner.TeamID = team
		}
		return scope.teams.roleFor(&owner) != ""
	}, nil
}

func (s *v2Server) streamApps(r *http.Request, st v2Stream, cursor int64, sel v2Selector, access *v2WatchAccess) {
	ctx := r.Context()
	defer s.feed.subscribe()()
	bookmark := time.NewTicker(s.cfg.BookmarkInterval)
	defer bookmark.Stop()
	fullPolls := 0
	for {
		poll := s.feed.next()
		head, changes, err := s.feed.read(ctx, cursor)
		if errors.Is(err, store.ErrResourceVersionCompacted) {
			_ = st.send(v2Event{Type: v2EventError, Object: v2Status{Code: http.StatusGone, Reason: v2ReasonExpired, Message: v2ExpiredMessage(cursor)}}, 0)
			return
		}
		if err != nil {
			return
		}
		if len(changes) >= s.cfg.Buffer {
			fullPolls++
		} else {
			fullPolls = 0
		}
		if fullPolls > 1 {
			_ = st.send(v2Event{Type: v2EventError, Object: v2Status{Code: http.StatusGone, Reason: v2ReasonSlow, Message: "watch fell too far behind; list again and resume from the list's metadata.resourceVersion", ResourceVersion: v2Version(cursor)}}, 0)
			return
		}
		if len(changes) > 0 {
			// Closing is safe: the client resumes from the last event it got.
			if access, err = s.watchAccess(r, access); err != nil {
				s.rt.logger.Warn("api: v2 watch: resolve caller failed, closing the stream", slog.String("error", err.Error()))
				return
			}
		}
		for _, c := range changes {
			cursor = c.Version
			ev, ok := s.appEvent(ctx, c, sel, access)
			if c.Op == store.ResourceOpDeleted {
				access.deleted(c.Name)
			}
			if !ok {
				continue
			}
			if err := st.send(ev, c.Version); err != nil {
				s.rt.logger.Debug("api: v2 watch consumer dropped", slog.String("error", err.Error()))
				return
			}
		}
		if len(changes) < s.cfg.Buffer && head > cursor {
			cursor = head
		}
		select {
		case <-ctx.Done():
			return
		case <-bookmark.C:
			meta := v2Object{APIVersion: s.apiVersion(), Kind: v2KindApp, Metadata: v2Metadata{ResourceVersion: v2Version(cursor)}}
			if err := st.send(v2Event{Type: v2EventBookmark, Object: meta}, cursor); err != nil {
				return
			}
		case <-poll:
		}
	}
}

// appEvent maps one change for this caller; ok is false when the caller may
// not read the app and the change's project, or it does not match the selector.
func (s *v2Server) appEvent(ctx context.Context, c store.ResourceChange, sel v2Selector, access *v2WatchAccess) (v2Event, bool) {
	if !access.canRead(c.Name) {
		return v2Event{}, false
	}
	svc, err := store.AppSnapshot(c.Object)
	if err != nil || svc.Name == "" {
		svc = store.DesiredService{Name: c.Name, ProjectID: c.Namespace}
	}
	// A deletion carries no namespace; its snapshot holds the project.
	project := c.Namespace
	if c.Op == store.ResourceOpDeleted {
		project = svc.ProjectID
	}
	if access.project != nil && !access.project(project) {
		return v2Event{}, false
	}
	if !sel.matches(svc.Labels) {
		return v2Event{}, false
	}
	objs, err := s.appObjects(ctx, []store.DesiredService{svc}, map[string]int64{svc.Name: c.Version}, false)
	if err != nil || len(objs) == 0 {
		return v2Event{}, false
	}
	if c.Op == store.ResourceOpDeleted {
		objs[0].Status = nil
	}
	return v2Event{Type: c.Op, Object: objs[0]}, true
}
