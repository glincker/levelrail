package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/addons"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/plugin"
)

// Same shapes the pack manifest enforces, checked again here so a request
// can never name a path outside a pack.
var (
	addonLocaleRe = lazyre.New(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8}){0,2}$`)
	addonNSRe     = lazyre.New(`^[A-Za-z][A-Za-z0-9_-]{0,39}$`)
)

type addonsHolder struct {
	mu    sync.Mutex
	store *addons.Store
	key   addonsStoreKey
	// client is built once; tests set its fetchers to avoid the network.
	client *addons.Client
}

type addonsStoreKey struct {
	keep   int
	packB  int64
	maxAge int64
}

// addonStore returns the store for the current settings, or false when add-ons are off.
func (rt *Router) addonStore(r *http.Request) (*addons.Store, bool, error) {
	return rt.addonStoreCtx(r.Context())
}

func (rt *Router) addonStoreCtx(ctx context.Context) (*addons.Store, bool, error) {
	cfg := rt.runtimeSettings.ReadAddonsLimits(ctx)
	if !cfg.Enabled || rt.dataDir == "" {
		return nil, false, nil
	}
	key := addonsStoreKey{keep: cfg.Keep, packB: cfg.MaxPackBytes, maxAge: int64(cfg.IndexMaxAge)}
	h := &rt.addonsState
	h.mu.Lock()
	defer h.mu.Unlock()
	lim := addons.DefaultLimits()
	lim.MaxPackBytes = cfg.MaxPackBytes
	lim.IndexMaxAge = cfg.IndexMaxAge
	if h.store != nil {
		if h.key != key {
			h.store.Reconfigure(cfg.Keep, lim)
			h.key = key
		}
		return h.store, true, nil
	}
	st, err := addons.NewStore(rt.dataDir, cfg.Keep, lim)
	if err != nil {
		return nil, true, err
	}
	h.store, h.key = st, key
	// Age is skipped on purpose: a stale index still carries revocations that must hold after a restart.
	revLim := lim
	revLim.IndexMaxAge = 0
	if idx, err := h.clientLocked(rt.dataDir, rt.DownloadMirror).Cached(addons.Roots(addons.PinnedRoots(), cfg.TrustedRoots), revLim); err == nil {
		st.SetIndex(idx)
	}
	return st, true, nil
}

func (h *addonsHolder) clientLocked(dataDir string, mirror plugin.MirrorBase) *addons.Client {
	if h.client == nil {
		c := addons.NewClient(dataDir)
		c.FetchIndex, c.FetchFile = plugin.MirroredIndex(mirror, c.FetchIndex), plugin.Mirrored(mirror, c.FetchFile)
		h.client = c
	}
	return h.client
}

func (rt *Router) handleListAddons(w http.ResponseWriter, r *http.Request) {
	st, on, err := rt.addonStore(r)
	if !on {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		rt.internalError(w, "addons store", err)
		return
	}
	list, err := st.List()
	if err != nil {
		rt.internalError(w, "addons list", err)
		return
	}
	if list == nil {
		list = []addons.Installed{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (rt *Router) handleAddonLangFile(w http.ResponseWriter, r *http.Request) {
	st, on, err := rt.addonStore(r)
	if !on {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		rt.internalError(w, "addons store", err)
		return
	}
	locale := r.PathValue("locale")
	ns, ok := strings.CutSuffix(r.PathValue("ns"), ".json")
	if !ok || !addonLocaleRe.MatchString(locale) || !addonNSRe.MatchString(ns) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	// Language pack ids follow lang-<locale in lower case>.
	data, err := st.ReadFile(addons.KindLanguage, "lang-"+strings.ToLower(locale), ns+".json")
	switch {
	case err == nil:
	case errors.Is(err, addons.ErrNotInstalled), errors.Is(err, addons.ErrUnsafePath), errors.Is(err, addons.ErrRevoked):
		writeError(w, http.StatusNotFound, "not found")
		return
	default:
		rt.internalError(w, "addons read file", err)
		return
	}
	sum := sha256.Sum256(data)
	etag := `"` + hex.EncodeToString(sum[:]) + `"`
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("ETag", etag)
	h.Set("Cache-Control", "private, no-cache")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(data)
}
