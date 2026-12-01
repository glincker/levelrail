package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

const (
	gravatarTimeout  = 3 * time.Second
	gravatarMaxBody  = 128 << 10
	gravatarMaxRedir = 2
	gravatarNegative = 10 * time.Minute
	gravatarErrorTTL = 10 * time.Second
	gravatarBase     = "https://gravatar.com/avatar/"
	gravatarQuery    = "?s=256&d=404"
)

// gravatarHosts is the only set of hosts a Gravatar request or redirect may reach.
var gravatarHosts = map[string]bool{"gravatar.com": true, "www.gravatar.com": true, "secure.gravatar.com": true}

var gravatarMimes = map[string]bool{"image/jpeg": true, "image/png": true, "image/gif": true, "image/webp": true}

type gravatarEntry struct {
	img     store.OrgAvatar
	missing bool
	expires time.Time
}

// gravatarResolver fetches Gravatars on the server and keeps them in a bounded in-memory cache,
// so a browser never contacts gravatar.com. The zero value is ready; tests set client.
type gravatarResolver struct {
	mu      sync.Mutex
	entries map[string]gravatarEntry
	client  *http.Client
	flight  singleflight.Group
}

func (g *gravatarResolver) httpClient() *http.Client {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.client == nil {
		c := netguard.NewClientAllowing()
		c.Timeout = gravatarTimeout
		c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) > gravatarMaxRedir || req.URL.Scheme != "https" || !gravatarHosts[req.URL.Hostname()] {
				return errors.New("gravatar redirect refused")
			}
			return nil
		}
		g.client = c
	}
	return g.client
}

// gravatarFor returns the Gravatar of the user when the instance setting, the user's own
// preference and an empty uploaded-photo slot all allow it. Nothing is fetched otherwise.
func (rt *Router) gravatarFor(ctx context.Context, userID string) (store.OrgAvatar, bool) {
	if !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyProfileGravatarEnabled) {
		return store.OrgAvatar{}, false
	}
	db := rt.accountDB()
	if db == nil || rt.auth == nil {
		return store.OrgAvatar{}, false
	}
	prefs, err := db.GetUserPreferences(ctx, userID)
	if err != nil || !prefs.Gravatar {
		return store.OrgAvatar{}, false
	}
	user, err := rt.auth.GetUserByID(ctx, userID)
	if err != nil || strings.TrimSpace(user.Email) == "" {
		return store.OrgAvatar{}, false
	}
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(user.Email))))
	ttl := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyProfileGravatarTTL)
	limit := rt.runtimeSettings.Int(ctx, runtimesettings.KeyProfileGravatarMax)
	return rt.gravatar.lookup(ctx, hex.EncodeToString(sum[:]), ttl, limit)
}

func (g *gravatarResolver) lookup(ctx context.Context, hash string, ttl time.Duration, limit int) (store.OrgAvatar, bool) {
	now := time.Now()
	g.mu.Lock()
	if e, ok := g.entries[hash]; ok && now.Before(e.expires) {
		g.mu.Unlock()
		return e.img, !e.missing
	}
	g.mu.Unlock()

	// One fetch per hash at a time, detached from the caller so a cancel never poisons the cache.
	v, _, _ := g.flight.Do(hash, func() (any, error) {
		img, status := g.fetch(context.WithoutCancel(ctx), hash)
		e := gravatarEntry{img: img, missing: status != gravatarFound}
		switch status {
		case gravatarFound:
			e.expires = now.Add(ttl)
		case gravatarAbsent:
			e.expires = now.Add(min(ttl, gravatarNegative))
		default:
			e.expires = now.Add(min(ttl, gravatarErrorTTL))
		}
		g.store(hash, e, limit, now)
		return e, nil
	})
	e := v.(gravatarEntry)
	return e.img, !e.missing
}

// store keeps the entry, evicting expired then arbitrary ones past limit; the limit is clamped
// by its setting so the worst case stays near 64 MiB of bodies.
func (g *gravatarResolver) store(hash string, e gravatarEntry, limit int, now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.entries == nil {
		g.entries = map[string]gravatarEntry{}
	}
	if len(g.entries) >= limit {
		for k, old := range g.entries {
			if now.After(old.expires) {
				delete(g.entries, k)
			}
		}
		for k := range g.entries {
			if len(g.entries) < limit {
				break
			}
			delete(g.entries, k)
		}
	}
	g.entries[hash] = e
}

type gravatarStatus int

const (
	gravatarFound gravatarStatus = iota
	gravatarAbsent
	gravatarFailed
)

// fetch asks gravatar.com for the image by the email hash only; any failure counts as missing.
func (g *gravatarResolver) fetch(ctx context.Context, hash string) (store.OrgAvatar, gravatarStatus) {
	ctx, cancel := context.WithTimeout(ctx, gravatarTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, gravatarBase+hash+gravatarQuery, nil)
	if err != nil || !gravatarHosts[req.URL.Hostname()] {
		return store.OrgAvatar{}, gravatarFailed
	}
	req.Header.Set("Accept", "image/jpeg, image/png")
	req.Header.Set("User-Agent", "levelrail")
	resp, err := g.httpClient().Do(req) //nolint:gosec // host is fixed to gravatar.com above
	if err != nil {
		return store.OrgAvatar{}, gravatarFailed
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return store.OrgAvatar{}, gravatarAbsent
	}
	if resp.StatusCode != http.StatusOK {
		return store.OrgAvatar{}, gravatarFailed
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, gravatarMaxBody+1))
	if err != nil || len(body) == 0 || len(body) > gravatarMaxBody {
		return store.OrgAvatar{}, gravatarFailed
	}
	declared := strings.ToLower(strings.TrimSpace(strings.SplitN(resp.Header.Get("Content-Type"), ";", 2)[0]))
	sniffed := http.DetectContentType(body[:min(imageSniffBytes, len(body))])
	if !gravatarMimes[declared] || declared != sniffed {
		return store.OrgAvatar{}, gravatarFailed
	}
	sum := sha256.Sum256(body)
	return store.OrgAvatar{Mime: declared, Bytes: body, SHA: hex.EncodeToString(sum[:])}, gravatarFound
}
