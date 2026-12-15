package api

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/kit/semver"
	"github.com/glincker/levelrail/kit/upgrade"
)

// discoverMirror is swapped in tests; production reads the mirror's latest.json.
// An entry is "base" or "base|latest_json_url".
var discoverMirror = func(ctx context.Context, entry, channel string) (selfupgrade.Discovered, error) {
	e, err := runtimesettings.ParseMirrorEntry(entry)
	if err != nil {
		return selfupgrade.Discovered{}, err
	}
	return selfupgrade.Discoverer{Repo: githubRepo}.FromMirrorListing(ctx, e.Base, e.Discovery, channel)
}

// discoverMirrors asks each mirror entry and returns the newest tag it heard, so a
// stale first mirror cannot hold the update path back. Non-semver tags (edge) keep the first answer.
func discoverMirrors(ctx context.Context, entries []string, channel string) (selfupgrade.Discovered, error) {
	var errs []error
	var best selfupgrade.Discovered
	have := false
	for _, e := range entries {
		if strings.TrimSpace(e) == "" {
			continue
		}
		found, err := discoverMirror(ctx, e, channel)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !have {
			best, have = found, true
			continue
		}
		if cmp, ok := semver.Compare(found.Tag, best.Tag); ok && cmp > 0 {
			best = found
		}
	}
	if have {
		return best, nil
	}
	if len(errs) == 0 {
		return selfupgrade.Discovered{}, errors.New("no fallback mirror is configured")
	}
	return selfupgrade.Discovered{}, errors.Join(errs...)
}

// fallbackMirrorEntries is the live ordered mirror list as "base|listing" entries:
// updates.fallback_release_base_url first, then updates.fallback_mirrors.
func (rt *Router) fallbackMirrorEntries(ctx context.Context) []string {
	if rt == nil || rt.runtimeSettings == nil {
		return nil
	}
	var out []string
	for _, e := range runtimesettings.FallbackMirrorsFrom(ctx, rt.runtimeSettings) {
		if e.Discovery != "" {
			out = append(out, e.Base+"|"+e.Discovery)
		} else {
			out = append(out, e.Base)
		}
	}
	return out
}

// mirrorRelease names the channel's newest tag from the mirror listing. Like the
// public release pages it carries no notes, so callers treat it as a fallback.
func mirrorRelease(ctx context.Context, entries []string, channel string) (*upgrade.Release, error) {
	found, err := discoverMirrors(ctx, entries, channel)
	if err != nil {
		return nil, err
	}
	rel := &upgrade.Release{Tag: found.Tag, URL: found.URL, PublishedAt: found.PublishedAt}
	if channel == upgrade.ChannelEdge {
		sha := strings.TrimPrefix(found.Tag, edgeTagPrefix)
		rel.Kind, rel.Commit, rel.Image = upgrade.KindEdgeImage, sha, upgrade.EdgeImage(githubRepo)
	}
	return rel, nil
}

// channelState remembers, per non-stable channel, whether the last lookup failed
// (the cached list is stale) and which tag came only from the mirror listing.
type channelState struct {
	mu       sync.Mutex
	stale    map[string]bool
	mirrored map[string]string
}

func (s *channelState) record(channel string, stale bool, mirrorTag string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stale == nil {
		s.stale, s.mirrored = map[string]bool{}, map[string]string{}
	}
	s.stale[channel], s.mirrored[channel] = stale, mirrorTag
}

func (s *channelState) isStale(channel string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stale[channel]
}

func (s *channelState) fromMirror(channel, tag string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return tag != "" && s.mirrored[channel] == tag
}

// channelRelease is the beta and edge lookup: cache, then GitHub, then the
// mirror listing, then the stale cache. A stale answer is flagged so automatic
// updates hold, the same rule stable already follows.
func (rt *Router) channelRelease(ctx context.Context, channel string) (*upgrade.Release, bool) {
	return rt.channelReleaseVia(ctx, channel, func() []string { return rt.fallbackMirrorEntries(ctx) })
}

func (rt *Router) channelReleaseVia(ctx context.Context, channel string, mirrors func() []string) (*upgrade.Release, bool) {
	if release, ok := rt.channelUpdatesCache.Fresh(updatesCacheTTL, channel); ok {
		return release, true
	}
	fetched, err := rt.upgradeFetchers.LatestForChannel(ctx, channel)
	if err == nil {
		rt.channelUpdatesCache.Set(channel, fetched)
		rt.channels.record(channel, false, "")
		return fetched, true
	}
	if entries := mirrors(); len(entries) > 0 {
		if rel, merr := mirrorRelease(ctx, entries, channel); merr == nil {
			rt.channelUpdatesCache.Set(channel, rel)
			rt.channels.record(channel, false, rel.Tag)
			return rel, true
		}
	}
	rt.channels.record(channel, true, "")
	return rt.channelUpdatesCache.Stale(channel)
}

// discoverForChannel is the self-upgrade release list fallback: beta installs
// learn their prerelease from the mirror listing, others the newest stable tag.
func (rt *Router) discoverForChannel(ctx context.Context) (*githubRelease, error) {
	mirror := rt.fallbackMirrorEntries(ctx)
	if rt.currentUpdateChannel(ctx) == upgrade.ChannelBeta && len(mirror) > 0 {
		if rel, err := mirrorRelease(ctx, mirror, upgrade.ChannelBeta); err == nil {
			return &githubRelease{TagName: rel.Tag, HTMLURL: rel.URL, PublishedAt: rel.PublishedAt, Fallback: true}, nil
		}
	}
	return discoverStableReleaseVia(ctx, mirror...)
}
