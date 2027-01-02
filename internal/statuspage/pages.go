package statuspage

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// DefaultPageID names the default page: it shows every component no extra page owns.
const DefaultPageID = ""

// SubPagePath is the public prefix of the extra pages, followed by the slug.
const SubPagePath = PagePath + "/p/"

// assetPrefix is what ".json", ".rss" and ".atom" append to. A sub page path
// ends in a wildcard segment, which the router cannot match with a suffix.
func assetPrefix(base string) string {
	// ref: 4bd08679c5b5
	if base == PagePath {
		return base
	}
	return base + "/status"
}

// IncidentOnPage reports whether an incident touching componentIDs belongs on pageID. owner maps
// component id to extra page. An incident with no components is a default page announcement.
func IncidentOnPage(pageID string, owner map[string]string, componentIDs []string) bool {
	if len(componentIDs) == 0 {
		return pageID == DefaultPageID
	}
	for _, id := range componentIDs {
		if owner[id] == pageID {
			return true
		}
	}
	return false
}

func scopeToPage(pageID string, owner map[string]string, comps []store.StatusComponent,
	incidents []store.StatusIncident) ([]store.StatusComponent, []store.StatusIncident) {
	outComps := make([]store.StatusComponent, 0, len(comps))
	for _, c := range comps {
		if owner[c.ID] == pageID {
			outComps = append(outComps, c)
		}
	}
	outIncidents := make([]store.StatusIncident, 0, len(incidents))
	for _, i := range incidents {
		if IncidentOnPage(pageID, owner, i.ComponentIDs) {
			outIncidents = append(outIncidents, i)
		}
	}
	return outComps, outIncidents
}

type pageCacheKey struct {
	id      string
	history bool
}

type pageCacheEntry struct {
	view View
	at   time.Time
}

// PageView returns an extra page's view, cached per page. history selects the archive window.
func (s *Service) PageView(ctx context.Context, p store.StatusSubPage, history bool) (View, error) {
	key := pageCacheKey{id: p.ID, history: history}
	s.mu.Lock()
	if e, ok := s.pages[key]; ok && s.now().Sub(e.at) < s.cfg.CacheTTL {
		s.mu.Unlock()
		return e.view, nil
	}
	gen := s.gen
	s.mu.Unlock()

	window := recentWindow
	if history {
		window = time.Duration(s.archiveDays(ctx)) * 24 * time.Hour
	}
	v, err := s.buildPage(ctx, p.ID, p.StatusPageSettings, window)
	if err != nil {
		return View{}, fmt.Errorf("statuspage: page view: %w", err)
	}
	s.mu.Lock()
	if gen == s.gen {
		if s.pages == nil {
			s.pages = map[pageCacheKey]pageCacheEntry{}
		}
		s.pages[key] = pageCacheEntry{view: v, at: s.now()}
	}
	s.mu.Unlock()
	return v, nil
}

// anyPageEnabled reports whether an extra page is switched on, so sampling still runs for it.
func (s *Service) anyPageEnabled(ctx context.Context) (bool, error) {
	pages, err := s.store.ListStatusPages(ctx)
	if err != nil {
		return false, fmt.Errorf("statuspage: list pages: %w", err)
	}
	for _, p := range pages {
		if p.Enabled {
			return true, nil
		}
	}
	return false, nil
}
