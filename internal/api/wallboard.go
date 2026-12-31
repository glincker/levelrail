package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	wallboardHeader      = "X-Wallboard-Token"
	wallboardDefaultDays = 30
	wallboardMaxDays     = 365
	wallboardMaxName     = 60
)

// WallboardStore keeps board links and reads the latest backup of a database.
type WallboardStore interface {
	SaveWallboardToken(ctx context.Context, t store.WallboardToken) error
	ListWallboardTokens(ctx context.Context) ([]store.WallboardToken, error)
	GetWallboardTokenByHash(ctx context.Context, hash string) (store.WallboardToken, error)
	DeleteWallboardToken(ctx context.Context, id string) error
	ListDesiredDatabases(ctx context.Context) ([]store.DesiredDatabase, error)
	LatestBackupsForDatabases(ctx context.Context, names []string) (map[string]store.BackupHistory, error)
}

type wallboardState struct {
	store   WallboardStore
	mu      sync.Mutex
	limiter *apiRateLimiter
}

// WithWallboard enables read-only wall board links.
func WithWallboard(s WallboardStore) Option {
	// ref: 70b2aac195ba
	return func(rt *Router) { rt.wallboard = &wallboardState{store: s} }
}

type wallboardLinkResource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
	ExpiresAt string `json:"expires_at"`
	// Token is returned once, when the link is created.
	Token string `json:"token,omitempty"`
}

type wallboardLinksResource struct {
	Links []wallboardLinkResource `json:"links"`
}

type createWallboardRequest struct {
	Name string `json:"name"`
	Days int    `json:"days"`
}

// wallboardItem is all the board shows of anything: a name and a state.
type wallboardItem struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

type wallboardBoard struct {
	GeneratedAt time.Time       `json:"generated_at"`
	Servers     []wallboardItem `json:"servers"`
	Apps        []wallboardItem `json:"apps"`
	Backups     []wallboardItem `json:"backups"`
	Alerts      []wallboardItem `json:"alerts"`
}

func (rt *Router) registerWallboardRoutes(mux *http.ServeMux) {
	// Manage wall board links.
	mux.HandleFunc("GET /api/v1/wallboards", rt.requireAbility(AbilityRoot, rt.handleListWallboards))
	// Creates a link; the token is returned once.
	mux.HandleFunc("POST /api/v1/wallboards", rt.requireAbility(AbilityRoot, rt.handleCreateWallboard))
	// Revokes a link.
	mux.HandleFunc("DELETE /api/v1/wallboards/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteWallboard))
	// Public: authenticated by the link token in a header, so it never lands in URL logs.
	mux.HandleFunc("GET /api/v1/hooks/wallboard", rt.handlePublicWallboard)
}

func wallboardHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func toWallboardLink(t store.WallboardToken) wallboardLinkResource {
	return wallboardLinkResource{ID: t.ID, Name: t.Name, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt}
}

func (rt *Router) handleListWallboards(w http.ResponseWriter, r *http.Request) {
	res := wallboardLinksResource{Links: []wallboardLinkResource{}}
	if rt.wallboard != nil {
		list, err := rt.wallboard.store.ListWallboardTokens(r.Context())
		if err != nil {
			rt.internalError(w, "api: wall board: list failed", err)
			return
		}
		for _, t := range list {
			res.Links = append(res.Links, toWallboardLink(t))
		}
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) handleCreateWallboard(w http.ResponseWriter, r *http.Request) {
	if rt.wallboard == nil {
		writeError(w, http.StatusNotImplemented, "wall boards are not configured on this control plane")
		return
	}
	req, ok := decodeJSON[createWallboardRequest](w, r, 1<<10)
	if !ok {
		return
	}
	if req.Days == 0 {
		req.Days = wallboardDefaultDays
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > wallboardMaxName || req.Days < 1 || req.Days > wallboardMaxDays {
		writeError(w, http.StatusBadRequest, "name is required (up to 60 characters) and days must be 1 to 365")
		return
	}
	secret := make([]byte, 32)
	id := make([]byte, 8)
	if _, err := rand.Read(secret); err != nil {
		rt.internalError(w, "api: wall board: create token failed", err)
		return
	}
	if _, err := rand.Read(id); err != nil {
		rt.internalError(w, "api: wall board: create id failed", err)
		return
	}
	token := base64.RawURLEncoding.EncodeToString(secret)
	now := time.Now().UTC()
	t := store.WallboardToken{ID: hex.EncodeToString(id), Name: name, TokenHash: wallboardHash(token),
		CreatedAt: now.Format(time.RFC3339), ExpiresAt: now.AddDate(0, 0, req.Days).Format(time.RFC3339)}
	if err := rt.wallboard.store.SaveWallboardToken(r.Context(), t); err != nil {
		rt.internalError(w, "api: wall board: save failed", err)
		return
	}
	res := toWallboardLink(t)
	noStore(w)
	res.Token = token
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, res)
}

func (rt *Router) handleDeleteWallboard(w http.ResponseWriter, r *http.Request) {
	if rt.wallboard == nil {
		writeError(w, http.StatusNotImplemented, "wall boards are not configured on this control plane")
		return
	}
	err := rt.wallboard.store.DeleteWallboardToken(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrWallboardTokenNotFound) {
		writeError(w, http.StatusNotFound, "link not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: wall board: delete failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *wallboardState) rateLimiter(rt *Router) *apiRateLimiter {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.limiter == nil {
		s.limiter = newAPIRateLimiter(runtimesettings.ClampLimit(runtimesettings.KeySharingViewRatePerMin, 0))
		s.limiter.source = func() int {
			if rt.runtimeSettings == nil {
				return 0
			}
			return rt.runtimeSettings.Limit(context.Background(), runtimesettings.KeySharingViewRatePerMin)
		}
	}
	return s.limiter
}

func (rt *Router) handlePublicWallboard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	notFound := func() { writeError(w, http.StatusNotFound, "link not found") }
	if rt.wallboard == nil {
		notFound()
		return
	}
	if ok, retry := rt.wallboard.rateLimiter(rt).allow("wallboard|" + clientIP(r)); !ok {
		writeRateLimited(w, retry)
		return
	}
	token := r.Header.Get(wallboardHeader)
	if token == "" {
		notFound()
		return
	}
	link, err := rt.wallboard.store.GetWallboardTokenByHash(r.Context(), wallboardHash(token))
	if errors.Is(err, store.ErrWallboardTokenNotFound) {
		notFound()
		return
	}
	if err != nil {
		rt.internalError(w, "api: wall board: resolve failed", err)
		return
	}
	if exp, err := time.Parse(time.RFC3339, link.ExpiresAt); err != nil || !time.Now().Before(exp) {
		notFound()
		return
	}
	board, err := rt.wallboardBoard(r.Context())
	if err != nil {
		rt.internalError(w, "api: wall board: build failed", err)
		return
	}
	writeJSON(w, http.StatusOK, board)
}

func (rt *Router) wallboardBoard(ctx context.Context) (wallboardBoard, error) {
	b := wallboardBoard{GeneratedAt: time.Now().UTC(), Servers: []wallboardItem{}, Apps: []wallboardItem{}, Backups: []wallboardItem{}, Alerts: []wallboardItem{}}
	if rt.nodes != nil {
		nodes, err := rt.nodes.ListNodes(ctx)
		if err != nil {
			return b, err
		}
		for _, n := range nodes {
			b.Servers = append(b.Servers, wallboardItem{Name: n.Name, State: string(n.Status)})
		}
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return b, err
	}
	buckets, err := rt.appStatusBuckets(ctx, svcs)
	if err != nil {
		return b, err
	}
	for name, state := range buckets {
		b.Apps = append(b.Apps, wallboardItem{Name: name, State: state})
	}
	slices.SortFunc(b.Apps, func(x, y wallboardItem) int { return strings.Compare(x.Name, y.Name) })
	dbs, err := rt.wallboard.store.ListDesiredDatabases(ctx)
	if err != nil {
		return b, err
	}
	scheduled := make([]string, 0, len(dbs))
	for _, d := range dbs {
		if d.BackupSchedule != "" {
			scheduled = append(scheduled, d.Name)
		}
	}
	latest, err := rt.wallboard.store.LatestBackupsForDatabases(ctx, scheduled)
	if err != nil {
		rt.logger.Warn("api: wall board: backup history skipped", slog.String("error", err.Error()))
	} else {
		for _, name := range scheduled {
			state := "none"
			if h, ok := latest[name]; ok {
				state = h.Status
			}
			b.Backups = append(b.Backups, wallboardItem{Name: name, State: state})
		}
	}
	b.Alerts, err = rt.wallboardAlerts(ctx)
	return b, err
}

// wallboardAlerts counts firing rules by kind and severity: rule names and targets are free text and stay private.
func (rt *Router) wallboardAlerts(ctx context.Context) ([]wallboardItem, error) {
	out := []wallboardItem{}
	lister, ok := rt.alertRules.(interface {
		ListRules(ctx context.Context) ([]alerting.Rule, error)
	})
	if !ok {
		return out, nil
	}
	rules, err := lister.ListRules(ctx)
	if err != nil {
		return out, err
	}
	counts := map[wallboardItem]int{}
	for _, r := range rules {
		if !r.Firing || !r.Enabled {
			continue
		}
		severity := r.Severity
		if severity == "" {
			severity = alerting.SeverityWarning
		}
		counts[wallboardItem{Name: strings.ReplaceAll(string(r.Kind), "_", " "), State: severity}]++
	}
	for item, n := range counts {
		if n > 1 {
			item.Name += " x" + strconv.Itoa(n)
		}
		out = append(out, item)
	}
	slices.SortFunc(out, func(x, y wallboardItem) int { return strings.Compare(x.Name+x.State, y.Name+y.State) })
	return out, nil
}
