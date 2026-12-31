package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"sync"

	"github.com/glincker/levelrail/internal/advisoryfeed"
	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

var (
	advisoryOnce sync.Once
	advisorySvc  *advisoryfeed.Service
)

// newAdvisoryFeed fetches through the guarded client, so a feed URL cannot reach internal addresses.
func newAdvisoryFeed(cfg advisoryfeed.Config) *advisoryfeed.Service {
	return advisoryfeed.New(cfg, netguard.NewClient())
}

// advisoryService is built from the environment on first use; with no feed
// configured it stays inert and costs nothing per request.
func advisoryService() *advisoryfeed.Service {
	advisoryOnce.Do(func() {
		advisorySvc = newAdvisoryFeed(advisoryfeed.ConfigFromEnv(os.Getenv))
	})
	return advisorySvc
}

// savedAdvisory is the service for a feed saved in the settings, rebuilt only when its config changes.
var savedAdvisory struct {
	mu  sync.Mutex
	cfg advisoryfeed.Config
	svc *advisoryfeed.Service
}

// advisories returns the live feed: saved values over the environment, else the environment one.
func (rt *Router) advisories(ctx context.Context) *advisoryfeed.Service {
	feed, feedSaved, err := rt.runtimeSettings.Saved(ctx, runtimesettings.KeyAdvisoryFeed)
	key, keySaved, kerr := rt.runtimeSettings.Saved(ctx, runtimesettings.KeyAdvisoryFeedKey)
	if err = errors.Join(err, kerr); err != nil {
		rt.logger.Warn("api: advisory feed settings unreadable", slog.String("error", err.Error()))
		return advisoryfeed.Unavailable(errors.New("the advisory feed settings could not be read"))
	}
	if !feedSaved && !keySaved {
		return advisoryService()
	}
	cfg := advisoryfeed.ConfigFromEnv(os.Getenv)
	if feedSaved {
		cfg.Source = feed
	}
	if keySaved {
		cfg.PubKey = key
	}
	savedAdvisory.mu.Lock()
	defer savedAdvisory.mu.Unlock()
	if savedAdvisory.svc == nil || savedAdvisory.cfg != cfg {
		savedAdvisory.cfg, savedAdvisory.svc = cfg, newAdvisoryFeed(cfg)
	}
	return savedAdvisory.svc
}

type advisoryResource struct {
	advisoryfeed.Snapshot
	Matches []advisoryfeed.Match `json:"matches"`
}

// runningImages lists what each visible app runs. Digests are looked up only
// when some advisory selects by digest.
func (rt *Router) runningImages(ctx context.Context, canSee func(string) bool, withDigest bool) []advisoryfeed.Image {
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.logger.Warn("api: advisories: list apps failed", slog.String("error", err.Error()))
		return nil
	}
	var out []advisoryfeed.Image
	for _, s := range svcs {
		if s.Image == "" || !canSee(s.Name) {
			continue
		}
		img := advisoryfeed.Image{App: s.Name, Ref: s.Image}
		if withDigest && rt.deployAttempts != nil {
			img.Digest = rt.servingDigest(ctx, s)
		}
		out = append(out, img)
	}
	return out
}

func (rt *Router) servingDigest(ctx context.Context, s store.DesiredService) string {
	digest := ""
	err := rt.walkDeployAttempts(ctx, s.Name, func(a store.DeployAttempt) bool {
		if a.Status != store.DeployAttemptStatusSucceeded || a.Image != s.Image {
			return false
		}
		if a.DigestReason == store.DigestReasonResolved || a.DigestReason == store.DigestReasonPinned {
			digest = a.ImageDigest
		}
		return true
	})
	if err != nil {
		return ""
	}
	return digest
}

func (rt *Router) advisoryReport(r *http.Request) (advisoryResource, error) {
	svc := rt.advisories(r.Context())
	if !svc.Enabled() {
		return advisoryResource{Snapshot: advisoryfeed.Snapshot{Entries: []advisoryfeed.Entry{}}, Matches: []advisoryfeed.Match{}}, nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		return advisoryResource{}, fmt.Errorf("advisories: %w", err)
	}
	snap := svc.Snapshot(r.Context())
	images := rt.runningImages(r.Context(), canSee, snap.UsesDigests())
	snap, matches := svc.Match(r.Context(), images)
	if matches == nil {
		matches = []advisoryfeed.Match{}
	}
	return advisoryResource{Snapshot: snap, Matches: matches}, nil
}

// handleSecurityAdvisories handles GET /api/v1/security/advisories.
func (rt *Router) handleSecurityAdvisories(w http.ResponseWriter, r *http.Request) {
	res, err := rt.advisoryReport(r)
	if err != nil {
		rt.internalError(w, "api: security advisories failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// advisoryAttentionItems is one grouped item, so a feed with many matches
// stays a single line with the per-app detail in params.
func (rt *Router) advisoryAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if !rt.advisories(r.Context()).Enabled() || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	res, err := rt.advisoryReport(r)
	if err != nil || len(res.Matches) == 0 {
		return nil
	}
	return []attention.Item{advisoryItem(res)}
}

func advisoryItem(res advisoryResource) attention.Item {
	apps := map[string]bool{}
	worst := ""
	var detail string
	for i, m := range res.Matches {
		apps[m.App] = true
		if advisoryfeed.SeverityRank(m.Severity) > advisoryfeed.SeverityRank(worst) {
			worst = m.Severity
		}
		if i > 0 {
			detail += "; "
		}
		detail += fmt.Sprintf("%s: %s (%s), %s", m.App, m.AdvisoryID, m.Severity, m.Hint)
	}
	names := make([]string, 0, len(apps))
	for a := range apps {
		names = append(names, a)
	}
	sort.Strings(names)
	sev := attention.Warning
	if worst == advisoryfeed.SeverityCritical {
		sev = attention.Critical
	}
	subject := fmt.Sprintf("%d running images", len(res.Matches))
	if len(res.Matches) == 1 {
		subject = "1 running image"
	}
	return feedItem(sev, attention.KindAdvisoryMatch, subject, detail+" [feed: "+res.Signature+"]", map[string]string{
		"matches":   fmt.Sprint(len(res.Matches)),
		"apps":      fmt.Sprint(len(names)),
		"worst":     worst,
		"signature": res.Signature,
	})
}

// AdvisoryHits lists running image matches at or above minSeverity for the alert engine; it is empty with no feed configured.
func (rt *Router) AdvisoryHits(ctx context.Context, minSeverity string) ([]alerting.AdvisoryHit, error) {
	svc := rt.advisories(ctx)
	if !svc.Enabled() {
		return nil, nil
	}
	snap := svc.Snapshot(ctx)
	images := rt.runningImages(ctx, func(string) bool { return true }, snap.UsesDigests())
	_, matches := svc.Match(ctx, images)
	floor := advisoryfeed.SeverityRank(minSeverity)
	var out []alerting.AdvisoryHit
	for _, m := range matches {
		if advisoryfeed.SeverityRank(m.Severity) >= floor {
			out = append(out, alerting.AdvisoryHit{App: m.App, AdvisoryID: m.AdvisoryID, Severity: m.Severity, FixedIn: m.FixedIn})
		}
	}
	return out, nil
}
