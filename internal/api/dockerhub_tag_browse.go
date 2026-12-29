package api

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/registryvendor"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/dockerhub"
)

const (
	dockerHubTagDefaultCacheSecs = 300
	dockerHubTagDefaultMaxLimit  = 100
	dockerHubTagCacheMaxEntries  = 256
	dockerHubTagTimeout          = 20 * time.Second
)

var dockerHubImageSegment = lazyre.New(`^[a-z0-9][a-z0-9._-]{0,127}$`)

// DockerHubTagBrowser is the surface the tag picker needs beyond the account
// client. *dockerhub.Client satisfies it; a double that does not makes the
// route answer 501.
type DockerHubTagBrowser interface {
	ListTagsMatching(ctx context.Context, cred dockerhub.Credentials, namespace, repository, nameFilter string, page, pageSize int) (dockerhub.TagPage, error)
	CachedPullLimits(ctx context.Context, cred dockerhub.Credentials, ttl time.Duration, refresh bool) (dockerhub.PullLimits, time.Time, bool, error)
}

type dockerHubTagEntry struct {
	Name          string   `json:"name"`
	SizeBytes     int64    `json:"size_bytes"`
	UpdatedAt     string   `json:"updated_at,omitempty"`
	Digest        string   `json:"digest,omitempty"`
	Architectures []string `json:"architectures"`
}

type dockerHubTagBrowseResponse struct {
	Image         string                   `json:"image"`
	Authenticated bool                     `json:"authenticated"`
	Tags          []dockerHubTagEntry      `json:"tags"`
	HasMore       bool                     `json:"has_more"`
	PullLimit     *dockerHubLimitsResponse `json:"pull_limit"`
	Cached        bool                     `json:"cached"`
}

type dockerHubTagCacheItem struct {
	tags    []dockerHubTagEntry
	hasMore bool
	expires time.Time
}

// dockerHubTagCache holds tag lists in memory. The key carries the image,
// prefix, limit and which credential read it, so a list read with a token
// (which can include private tags) is never served to a caller that is only
// allowed the anonymous view. The tags of a public image are public registry
// data, which is why sharing one entry across callers is safe.
type dockerHubTagCache struct {
	mu    sync.Mutex
	items map[string]dockerHubTagCacheItem
}

func (c *dockerHubTagCache) load(key string, now time.Time) (dockerHubTagCacheItem, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	it, ok := c.items[key]
	if !ok || !now.Before(it.expires) {
		delete(c.items, key)
		return dockerHubTagCacheItem{}, false
	}
	return it, true
}

func (c *dockerHubTagCache) store(key string, it dockerHubTagCacheItem, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = map[string]dockerHubTagCacheItem{}
	}
	if len(c.items) >= dockerHubTagCacheMaxEntries {
		for k, v := range c.items {
			if !now.Before(v.expires) {
				delete(c.items, k)
			}
		}
		for len(c.items) >= dockerHubTagCacheMaxEntries {
			for k := range c.items {
				delete(c.items, k)
				break
			}
		}
	}
	c.items[key] = it
}

// parseDockerHubImage turns "nginx", "bitnami/redis", "docker.io/library/nginx:1.27"
// into namespace and repository, defaulting to the official "library" namespace.
func parseDockerHubImage(raw string) (namespace, repo string, ok bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	for _, p := range []string{"docker.io/", "index.docker.io/", "registry-1.docker.io/"} {
		s = strings.TrimPrefix(s, p)
	}
	if i := strings.Index(s, "@"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, ":"); i >= 0 && !strings.Contains(s[i:], "/") {
		s = s[:i]
	}
	parts := strings.Split(s, "/")
	switch len(parts) {
	case 1:
		namespace, repo = "library", parts[0]
	case 2:
		namespace, repo = parts[0], parts[1]
	default:
		return "", "", false
	}
	if !dockerHubImageSegment.MatchString(namespace) || !dockerHubImageSegment.MatchString(repo) {
		return "", "", false
	}
	return namespace, repo, true
}

// dockerHubBrowseCredential picks the saved Docker Hub token for the tag
// picker. Only a caller allowed to read sensitive data gets the token's view;
// everyone else, and any lookup problem, falls back to anonymous.
func (rt *Router) dockerHubBrowseCredential(r *http.Request) (id string, cred dockerhub.Credentials) {
	if rt.registryCredentials == nil || rt.registryCredentialSecrets == nil || !rt.dockerHubUseCredential(r.Context()) || !rt.callerHasAbility(r, AbilityReadSensitive) {
		return "", dockerhub.Credentials{}
	}
	list, err := rt.registryCredentials.ListRegistryCredentials(r.Context())
	if err != nil {
		return "", dockerhub.Credentials{}
	}
	for _, c := range list {
		if !registryvendor.IsDockerHubHost(c.RegistryHost) {
			continue
		}
		token, err := rt.registryCredentialSecrets.Resolve(r.Context(), store.RegistryCredentialSecretsKey(c.ID), "password")
		if err != nil || token == "" {
			continue
		}
		return c.ID, dockerhub.Credentials{Username: c.Username, Token: token}
	}
	return "", dockerhub.Credentials{}
}

// handleDockerHubTagBrowse handles GET /api/v1/registries/dockerhub/tags
// ?image=owner/name&q=prefix&limit=N for the tag picker: tags with size and
// update time, plus the pull limit left. The token never leaves the server.
func (rt *Router) handleDockerHubTagBrowse(w http.ResponseWriter, r *http.Request) {
	browser, _ := rt.dockerHubClient.(DockerHubTagBrowser)
	if browser == nil {
		writeError(w, http.StatusNotImplemented, "Docker Hub tag browsing is not configured on this control plane")
		return
	}
	q := r.URL.Query()
	ns, repo, ok := parseDockerHubImage(q.Get("image"))
	if !ok {
		writeError(w, http.StatusBadRequest, "image must look like name or owner/name")
		return
	}
	ctx := r.Context()
	maxLimit := rt.dockerHubInt(ctx, runtimesettings.KeyDockerHubTagMaxLimit, dockerHubTagDefaultMaxLimit)
	limit := rt.dockerHubPageSize(ctx)
	if v := strings.TrimSpace(q.Get("limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive number")
			return
		}
		limit = n
	}
	limit = min(limit, maxLimit)
	prefix := strings.ToLower(strings.TrimSpace(q.Get("q")))

	credID, cred := rt.dockerHubBrowseCredential(r)
	ctx, cancel := context.WithTimeout(ctx, dockerHubTagTimeout)
	defer cancel()

	key := strings.Join([]string{credID, ns, repo, prefix, strconv.Itoa(limit)}, "|")
	now := time.Now()
	res := dockerHubTagBrowseResponse{Image: ns + "/" + repo, Authenticated: cred.Present()}
	if it, hit := rt.dockerHubTagCache.load(key, now); hit {
		res.Tags, res.HasMore, res.Cached = it.tags, it.hasMore, true
	} else {
		// A prefix filter can drop rows of a page, so ask for the full cap then trim.
		pageSize := limit
		if prefix != "" {
			pageSize = maxLimit
		}
		page, err := browser.ListTagsMatching(ctx, cred, ns, repo, prefix, 1, pageSize)
		if err != nil {
			rt.writeDockerHubError(w, err, "tag-browse")
			return
		}
		res.Tags, res.HasMore = shapeDockerHubTags(page, prefix, limit)
		ttl := time.Duration(rt.dockerHubInt(ctx, runtimesettings.KeyDockerHubTagCacheSeconds, dockerHubTagDefaultCacheSecs)) * time.Second
		if ttl > 0 {
			rt.dockerHubTagCache.store(key, dockerHubTagCacheItem{tags: res.Tags, hasMore: res.HasMore, expires: now.Add(ttl)}, now)
		}
	}

	// A failed limit read must not hide the tags, so it only leaves pull_limit null.
	if lim, at, cached, err := browser.CachedPullLimits(ctx, cred, rt.dockerHubCacheTTL(ctx), false); err == nil {
		l := rt.toDockerHubLimits(ctx, credID, lim, at, cached)
		res.PullLimit = &l
		if lim.Known {
			w.Header().Set("RateLimit-Limit", strconv.Itoa(lim.Limit)+";w="+strconv.Itoa(lim.WindowSeconds))
			w.Header().Set("RateLimit-Remaining", strconv.Itoa(lim.Remaining)+";w="+strconv.Itoa(lim.WindowSeconds))
		}
	}
	writeJSON(w, http.StatusOK, res)
}

func shapeDockerHubTags(page dockerhub.TagPage, prefix string, limit int) ([]dockerHubTagEntry, bool) {
	out := make([]dockerHubTagEntry, 0, len(page.Tags))
	for _, t := range page.Tags {
		if prefix != "" && !strings.HasPrefix(strings.ToLower(t.Name), prefix) {
			continue
		}
		arch := t.Architectures
		if arch == nil {
			arch = []string{}
		}
		updated := t.LastPushed
		if updated == "" {
			updated = t.LastUpdated
		}
		out = append(out, dockerHubTagEntry{Name: t.Name, SizeBytes: t.FullSize, UpdatedAt: updated, Digest: t.Digest, Architectures: arch})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt > out[j].UpdatedAt })
	more := page.HasNext
	if len(out) > limit {
		out, more = out[:limit], true
	}
	return out, more
}
