package upgrade

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/kit/semver"
)

// Update channels a running build can compare itself against.
// ChannelStable is GitHub's own "latest release" concept (unchanged
// default behavior); ChannelBeta and ChannelEdge follow release.yml's
// own image-channel job scheme: a hyphenated SemVer tag (e.g.
// v1.2.3-beta.1) gets :beta, a main push gets :edge.
const (
	ChannelStable = "stable"
	ChannelBeta   = "beta"
	ChannelEdge   = "edge"
)

// ValidChannel reports whether c is one of the three recognized channels.
func ValidChannel(c string) bool {
	switch c {
	case ChannelStable, ChannelBeta, ChannelEdge:
		return true
	default:
		return false
	}
}

// DefaultCacheTTL is how long a Cache entry stays fresh before a caller
// should fetch again: shared by GET /api/v1/updates, updatecheck.Scheduler,
// and alerting's kind=version_skew evaluator, so none of them hits
// GitHub more often than this regardless of its own call cadence.
const DefaultCacheTTL = time.Hour

var channelHTTPClient = &http.Client{Timeout: 8 * time.Second}

// Release is the subset of a GitHub release, or (for the edge channel) a
// main-branch commit treated as a pseudo-release, that a channel-aware
// update check needs.
type Release struct {
	Tag         string
	URL         string
	PublishedAt string
	Body        string
	AssetNames  []string
	// Kind is KindRelease (or empty) for a GitHub release and KindEdgeImage
	// for the edge channel's pseudo-release. Commit and Image are set only
	// for the latter.
	Kind   string
	Commit string
	Image  string
}

// Release kinds. An edge pseudo-release is a commit on main shipped as the
// moving container image tag, never a GitHub release with binaries.
const (
	KindRelease   = "release"
	KindEdgeImage = "edge_image"
)

// EdgeImageTag is the moving image tag release.yml pushes on every main push.
const EdgeImageTag = "edge"

// IsEdge reports whether r is the edge channel's pseudo-release.
func (r *Release) IsEdge() bool { return r != nil && r.Kind == KindEdgeImage }

// EdgeImage returns the image reference the edge channel follows for repo
// ("owner/name").
func EdgeImage(repo string) string {
	return "ghcr.io/" + strings.ToLower(repo) + ":" + EdgeImageTag
}

type rawRelease struct {
	TagName     string `json:"tag_name"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
	Body        string `json:"body"`
	Prerelease  bool   `json:"prerelease"`
	Draft       bool   `json:"draft"`
	Assets      []struct {
		Name string `json:"name"`
	} `json:"assets"`
}

func (r rawRelease) toRelease() *Release {
	names := make([]string, 0, len(r.Assets))
	for _, a := range r.Assets {
		names = append(names, a.Name)
	}
	return &Release{Tag: r.TagName, URL: r.HTMLURL, PublishedAt: r.PublishedAt, Body: r.Body, AssetNames: names}
}

// githubGet decodes url's JSON body into out. A 404 reports its status
// with a nil error, the same "not found is a normal state, not a
// failure" convention internal/api/updates.go's defaultFetchLatestRelease
// already establishes.
func githubGet(ctx context.Context, url string, out any) (status int, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, fmt.Errorf("upgrade: build github request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := channelHTTPClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("upgrade: fetch github: %w", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode == http.StatusNotFound {
		return resp.StatusCode, nil
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return resp.StatusCode, fmt.Errorf("upgrade: github %s: unexpected status %d: %s", url, resp.StatusCode, string(body))
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return resp.StatusCode, fmt.Errorf("upgrade: decode github response: %w", err)
	}
	return resp.StatusCode, nil
}

// releasesListURL is the releases listing both channels read. /releases/latest
// is avoided on purpose: nested module releases (kit/v0.2.0) can hold the
// Latest badge and carry no binaries.
func releasesListURL(repo string) string {
	return "https://api.github.com/repos/" + repo + "/releases?per_page=30"
}

// FetchLatestStable returns the highest-semver non-prerelease, non-draft
// platform release. With no stable release it falls back to the highest
// prerelease (install.sh's rule). nil, nil means nothing has been published.
func FetchLatestStable(ctx context.Context, repo string) (*Release, error) {
	var rrs []rawRelease
	status, err := githubGet(ctx, releasesListURL(repo), &rrs)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	if rel := pickLatestStable(rrs); rel != nil {
		return rel, nil
	}
	return pickLatestPrerelease(rrs), nil
}

var productTagPattern = regexp.MustCompile(`^v[0-9]`)

// IsProductTag reports whether tag names a platform release (v1.2.3 or
// v0.2.0-beta.19). Nested Go module releases such as kit/v0.1.0 share the
// repository's releases list but are not installable versions.
func IsProductTag(tag string) bool {
	return productTagPattern.MatchString(tag) && !strings.Contains(tag, "/")
}

// FetchLatestBeta returns the highest-semver prerelease from GitHub's
// releases list, skipping drafts. nil, nil means no prerelease has ever been
// published.
func FetchLatestBeta(ctx context.Context, repo string) (*Release, error) {
	var rrs []rawRelease
	status, err := githubGet(ctx, releasesListURL(repo), &rrs)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	return pickLatestPrerelease(rrs), nil
}

// pickLatestPrerelease returns the highest-semver prerelease, non-draft
// platform release. GitHub's list order is by internal id, not version.
func pickLatestPrerelease(rrs []rawRelease) *Release {
	return pickHighest(rrs, true)
}

// pickLatestStable returns the highest-semver non-prerelease, non-draft
// platform release.
func pickLatestStable(rrs []rawRelease) *Release {
	return pickHighest(rrs, false)
}

func pickHighest(rrs []rawRelease, prerelease bool) *Release {
	var best *rawRelease
	for i := range rrs {
		rr := &rrs[i]
		if rr.Prerelease != prerelease || rr.Draft || !IsProductTag(rr.TagName) {
			continue
		}
		if _, ok := semver.Compare(rr.TagName, rr.TagName); !ok {
			continue
		}
		if best == nil {
			best = rr
			continue
		}
		if c, _ := semver.Compare(rr.TagName, best.TagName); c > 0 {
			best = rr
		}
	}
	if best == nil {
		return nil
	}
	return best.toRelease()
}

type commitResource struct {
	SHA     string `json:"sha"`
	HTMLURL string `json:"html_url"`
	Commit  struct {
		Committer struct {
			Date string `json:"date"`
		} `json:"committer"`
	} `json:"commit"`
}

// mainCommitShortSHALen matches release.yml's own main-<sha> Docker
// image tag scheme closely enough to be recognizable, without needing
// the full 40-character SHA in a version string an operator reads.
const mainCommitShortSHALen = 7

// FetchLatestEdge fetches the latest commit on main and reports it as a
// pseudo-release tagged "main-<short sha>", matching release.yml's own
// image-channel job scheme for what a main push's Docker image tag is
// (IMAGE_VERSION: main-<sha>). nil, nil means the lookup found nothing
// (an empty or inaccessible repo).
func FetchLatestEdge(ctx context.Context, repo string) (*Release, error) {
	var c commitResource
	status, err := githubGet(ctx, "https://api.github.com/repos/"+repo+"/commits/main", &c)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	sha := c.SHA
	if len(sha) > mainCommitShortSHALen {
		sha = sha[:mainCommitShortSHALen]
	}
	return &Release{
		Tag: "main-" + sha, URL: c.HTMLURL, PublishedAt: c.Commit.Committer.Date,
		Kind: KindEdgeImage, Commit: c.SHA, Image: EdgeImage(repo),
	}, nil
}

// Fetchers groups one fetch function per channel, the same overridable
// seam Router.fetchLatestRelease (internal/api/updates.go) already
// establishes for testing without a real outbound call.
type Fetchers struct {
	Stable func(context.Context) (*Release, error)
	Beta   func(context.Context) (*Release, error)
	Edge   func(context.Context) (*Release, error)
}

// DefaultFetchers wires the three real GitHub lookups above for repo ("owner/name").
func DefaultFetchers(repo string) Fetchers {
	return Fetchers{
		Stable: func(ctx context.Context) (*Release, error) { return FetchLatestStable(ctx, repo) },
		Beta:   func(ctx context.Context) (*Release, error) { return FetchLatestBeta(ctx, repo) },
		Edge:   func(ctx context.Context) (*Release, error) { return FetchLatestEdge(ctx, repo) },
	}
}

// LatestForChannel dispatches to the fetcher for channel, defaulting to
// Stable for an unrecognized or empty channel.
func (f Fetchers) LatestForChannel(ctx context.Context, channel string) (*Release, error) {
	switch channel {
	case ChannelBeta:
		return f.Beta(ctx)
	case ChannelEdge:
		return f.Edge(ctx)
	default:
		return f.Stable(ctx)
	}
}

// edgeSHA extracts the commit from a "main-<sha>" version. A built image
// carries the full 40 character sha, the lookup the short one, so they are
// compared by prefix.
func edgeSHA(v string) (string, bool) {
	sha, ok := strings.CutPrefix(v, "main-")
	return sha, ok && sha != ""
}

// goPseudoSuffix matches the "-0.<timestamp>-<sha>" tail Go stamps on a build
// of an untagged commit (v1.5.7-0.20261121034610-498c7b0d1ce9).
var goPseudoSuffix = regexp.MustCompile(`-(?:[0-9A-Za-z.]+\.)?0\.\d{14}-[0-9a-f]{12}$`)

// trimPseudo drops that tail so a build cut after a release branch squash is
// not called older than the release it carries (semver ranks v1.5.7-0.x below v1.5.7).
func trimPseudo(v string) string { return goPseudoSuffix.ReplaceAllString(v, "") }

// UpdateAvailable reports whether latest represents a newer build than
// currentVersion. A "dev" build never reports an update available:
// there is no meaningful newer build to compare an unreleased build
// against. Two SemVer tags compare by precedence (beta.9 < beta.15);
// anything else (edge's main-<sha>) falls back to inequality.
func UpdateAvailable(currentVersion string, latest *Release) bool {
	if latest == nil || currentVersion == "dev" {
		return false
	}
	if cur, ok := edgeSHA(currentVersion); ok {
		if want, ok := edgeSHA(latest.Tag); ok {
			return !strings.HasPrefix(cur, want) && !strings.HasPrefix(want, cur)
		}
	}
	cmp, ok := semver.Compare(trimPseudo(currentVersion), latest.Tag)
	if !ok {
		return latest.Tag != currentVersion
	}
	return cmp < 0
}

// Cache holds the last successful channel lookup, so GET /api/v1/updates
// and internal/updatecheck.Scheduler don't hit GitHub on every call.
// Keyed by channel (not just a bare TTL) so switching channels never
// serves a stale result cached for a different one.
type Cache struct {
	mu        sync.Mutex
	channel   string
	release   *Release
	fetched   bool
	fetchedAt time.Time
}

// NewCache returns an empty Cache, ready to use.
func NewCache() *Cache { return &Cache{} }

// Fresh returns the cached release for channel if one exists and is
// within ttl.
func (c *Cache) Fresh(ttl time.Duration, channel string) (*Release, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.fetched || c.channel != channel || time.Since(c.fetchedAt) > ttl {
		return nil, false
	}
	return c.release, true
}

// Stale returns whatever was last cached for channel, regardless of
// age, for use when a fresh fetch just failed.
func (c *Cache) Stale(channel string) (*Release, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.fetched || c.channel != channel {
		return nil, false
	}
	return c.release, true
}

// FetchedAt is when channel's cached result was looked up, nil if never or since expired.
func (c *Cache) FetchedAt(channel string) *time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.fetched || c.channel != channel || c.fetchedAt.IsZero() {
		return nil
	}
	at := c.fetchedAt
	return &at
}

// Expire marks the cached result stale so the next lookup refetches, while
// Stale still serves it if that fetch fails.
func (c *Cache) Expire() {
	c.mu.Lock()
	c.fetchedAt = time.Time{}
	c.mu.Unlock()
}

// Set records release as the latest lookup result for channel.
func (c *Cache) Set(channel string, release *Release) {
	c.mu.Lock()
	c.channel = channel
	c.release = release
	c.fetched = true
	c.fetchedAt = time.Now()
	c.mu.Unlock()
}
