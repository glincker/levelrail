package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/langeol"
	"github.com/glincker/levelrail/internal/repofix"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Why part of an answer could not be read. Stable for clients.
const (
	languageNoteRemote      = "remote_server"
	languageNoteNotLocal    = "image_not_local"
	languageNoteRepoSkipped = "repository_not_read"
)

type languageRuntime struct {
	Product string `json:"product"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Cycle   string `json:"cycle"`
	// Status is expired, ending, unknown or supported.
	Status string `json:"status"`
	EndsOn string `json:"ends_on,omitempty"`
	// Expected marks a date the project calls expected.
	Expected bool `json:"expected,omitempty"`
	// AtLeast marks a date published as the earliest end, not the end.
	AtLeast bool `json:"at_least,omitempty"`
	// Source and Where say where the version was read.
	Source    string   `json:"source"`
	Where     string   `json:"where"`
	DatesFrom string   `json:"dates_from"`
	Targets   []string `json:"targets"`
}

type languageApp struct {
	App      string            `json:"app"`
	Status   string            `json:"status"`
	Runtimes []languageRuntime `json:"runtimes"`
	Notes    []string          `json:"notes"`
}

type languageFleetResource struct {
	Items     []languageApp `json:"items"`
	Expired   int           `json:"expired"`
	Ending    int           `json:"ending"`
	Unknown   int           `json:"unknown"`
	CheckedOn string        `json:"checked_on"`
	Stale     bool          `json:"stale"`
	// MaxPick is how many apps one review may cover.
	MaxPick int `json:"max_pick"`
}

// languageState caches what was read and counts provider calls.
type languageState struct {
	mu    sync.Mutex
	found map[string]languageCached
	// checked is when each app's repository was last asked, so the budget rotates.
	checked map[string]time.Time
	flight  singleflight.Group
	reads   hourWindow
	pulls   hourWindow
	// tries limits write attempts per app, so one app cannot use up everyone's pulls.
	tries  map[string]*hourWindow
	macKey []byte
}

type languageCached struct {
	expires  time.Time
	findings []langeol.Finding
	note     string
	repo     languageRepo
}

type hourWindow struct {
	start time.Time
	used  int
}

func (w *hourWindow) take(limit int, now time.Time) bool {
	// ref: b584e342a164
	if now.Sub(w.start) >= time.Hour {
		w.start, w.used = now, 0
	}
	if w.used >= limit {
		return false
	}
	w.used++
	return true
}

func (s *languageState) get(key string) (languageCached, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.found[key]
	return c, ok && time.Now().Before(c.expires)
}

// put stores an entry and drops the expired ones, so the map stays bounded.
func (s *languageState) put(key string, c languageCached, ttl time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, v := range s.found {
		if !now.Before(v.expires) {
			delete(s.found, k)
		}
	}
	if ttl <= 0 {
		delete(s.found, key)
		return
	}
	if s.found == nil {
		s.found = map[string]languageCached{}
	}
	c.expires = now.Add(ttl)
	s.found[key] = c
}

func (s *languageState) lastChecked(app string) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.checked[app]
}

func (rt *Router) takeLanguageRead(ctx context.Context, app string) bool {
	limit := rt.runtimeSettings.Int(ctx, runtimesettings.KeyLanguageVersionRepoReads)
	rt.languageVersions.mu.Lock()
	defer rt.languageVersions.mu.Unlock()
	if !rt.languageVersions.reads.take(limit, time.Now()) {
		return false
	}
	if rt.languageVersions.checked == nil {
		rt.languageVersions.checked = map[string]time.Time{}
	}
	rt.languageVersions.checked[app] = time.Now()
	return true
}

func (rt *Router) languageSeconds(ctx context.Context, key string) time.Duration {
	return time.Duration(rt.runtimeSettings.Int(ctx, key)) * time.Second
}

// languageImageFindings reads the running image, its build record and its tag.
func (rt *Router) languageImageFindings(ctx context.Context, svc store.DesiredService) (env, record, ref []langeol.Finding, note string) {
	ref = langeol.FromImageRef(svc.Image, langeol.SourceImageRef)
	if rt.baseImages != nil {
		rows, err := rt.baseImages.List(ctx, svc.Name)
		if err != nil {
			rt.logger.Warn("api: language versions: list base images failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		}
		for _, row := range rows {
			if row.Image == svc.Image {
				record = append(record, langeol.FromImageRef(row.Ref, langeol.SourceBuildRecord)...)
			}
		}
	}
	// A same named local image is not proof of what another server runs.
	if svc.NodeID != "" && svc.NodeID != rt.localNodeID {
		return nil, record, ref, languageNoteRemote
	}
	inspector, ok := rt.imageResolver.(docker.ImageConfigInspector)
	if !ok || svc.Image == "" {
		return nil, record, ref, languageNoteNotLocal
	}
	key := "image\x00" + svc.Image
	if c, ok := rt.languageVersions.get(key); ok {
		return c.findings, record, ref, c.note
	}
	vars, _, found, err := inspector.InspectImageConfig(ctx, svc.Image)
	switch {
	case err != nil:
		rt.logger.Warn("api: language versions: inspect image failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return nil, record, ref, languageNoteNotLocal
	case !found:
		note = languageNoteNotLocal
	}
	env = langeol.FromEnv(vars)
	rt.languageVersions.put(key, languageCached{findings: env, note: note}, rt.languageSeconds(ctx, runtimesettings.KeyLanguageVersionCacheSeconds))
	return env, record, ref, note
}

// languageRepo is what was read from an app's repository. read is false when the
// repository was not looked at, and reason then says why.
type languageRepo struct {
	read   bool
	failed bool
	reason string
	src    repofix.Source
	files  map[string]string
}

func (p languageRepo) reader() repofix.Reader {
	return func(name string) (string, bool, error) {
		text, ok := p.files[name]
		return text, ok, nil
	}
}

func (p languageRepo) findings() []langeol.Finding {
	var out []langeol.Finding
	for _, name := range repofix.VersionFiles(p.src) {
		if text, ok := p.files[name]; ok {
			out = append(out, repofix.FileFindings(p.src, name, text)...)
		}
	}
	return out
}

// languageSnapshot reads every file detection or a change needs from one commit.
func languageSnapshot(ctx context.Context, gs store.GitSource, t repoFixPlan) (languageRepo, error) {
	out := languageRepo{
		read: true, files: map[string]string{},
		src: repofix.Source{
			BuildType: gs.BuildType, BuildPath: gs.BuildPath, BaseDir: gs.BaseDirectory,
			Instance: t.instance, Repo: t.Repo, Base: t.Base,
		},
	}
	read := repoFixReader(ctx, t)
	for _, name := range repofix.ReadFiles(out.src) {
		text, ok, err := read(name)
		if err != nil {
			return languageRepo{}, fmt.Errorf("read %s: %w", name, err)
		}
		if ok {
			out.files[name] = text
		}
	}
	return out, nil
}

// languageRepoKey names one source as one kind of caller sees it, so a changed
// source, a recreated app or other rights never get an earlier answer.
func (rt *Router) languageRepoKey(r *http.Request, gs store.GitSource, instance string) string {
	return fmt.Sprintf("repo\x00%q %q %q %q %q %q %q %d %q %t %t %t",
		gs.ServiceName, instance, gs.RepoURL, gs.Branch, gs.BaseDirectory, gs.BuildType, gs.BuildPath,
		gs.CreatedAt.UnixNano(), gs.ConnectionID, gs.AppAuth,
		rt.callerHasAbility(r, AbilityWriteSensitive), gitHubAppTokenAllowed(r.Context()))
}

// cacheLanguageRepo keeps a read, unless its files are too large to hold.
func (rt *Router) cacheLanguageRepo(ctx context.Context, key string, repo languageRepo) {
	size := 0
	for _, text := range repo.files {
		size += len(text)
	}
	ttl := rt.languageSeconds(ctx, runtimesettings.KeyLanguageVersionCacheSeconds)
	if size > rt.runtimeSettings.Int(ctx, runtimesettings.KeyLanguageVersionCacheMaxBytes) {
		ttl = 0
	}
	rt.languageVersions.put(key, languageCached{repo: repo}, ttl)
}

// languageRepoRead returns an app's version files, from cache when fresh. It never
// uses a credential for writing. wait bounds only the wait for a new read.
func (rt *Router) languageRepoRead(wait context.Context, r *http.Request, app string, fetch bool) languageRepo {
	ctx := r.Context()
	noSource := languageRepo{read: true, reason: repoFixNoSource}
	if rt.gitSources == nil {
		return noSource
	}
	gs, err := rt.gitSources.GetGitSource(ctx, app)
	if errors.Is(err, store.ErrGitSourceNotFound) || (err == nil && gs == nil) {
		return noSource
	}
	if err != nil {
		rt.logger.Warn("api: language versions: load git source failed", slog.String("name", app), slog.String("error", err.Error()))
		return languageRepo{reason: languageUnreadable}
	}
	instance, _, ok := rt.repoFixRepo(ctx, gs.RepoURL)
	if !ok {
		return languageRepo{reason: languageNotGitHub}
	}
	key := rt.languageRepoKey(r, *gs, instance)
	if c, ok := rt.languageVersions.get(key); ok {
		// Only the read that just failed counts against the list's failure limit.
		c.repo.failed = false
		return c.repo
	}
	if !fetch {
		return languageRepo{}
	}
	// Shared by callers with the same key, and finished for the cache even if one leaves.
	done := rt.languageVersions.flight.DoChan(key, func() (any, error) {
		return rt.languageFetch(r, app, key), nil
	})
	select {
	case res := <-done:
		out, _ := res.Val.(languageRepo)
		return out
	case <-wait.Done():
		return languageRepo{}
	}
}

func (rt *Router) languageFetch(r *http.Request, app, key string) languageRepo {
	// The caller's identity stays on the context, only its cancellation is dropped.
	base := context.WithoutCancel(r.Context())
	if !rt.takeLanguageRead(base, app) {
		return languageRepo{reason: languageRateLimited}
	}
	ctx, cancel := context.WithTimeout(base, rt.languageSeconds(base, runtimesettings.KeyLanguageVersionListTimeout))
	defer cancel()
	failTTL := rt.languageSeconds(base, runtimesettings.KeyLanguageVersionFailureCache)
	fail := func(out languageRepo) languageRepo {
		rt.languageVersions.put(key, languageCached{repo: out}, failTTL)
		return out
	}
	gs, t, reason, err := rt.repoFixTarget(r.WithContext(ctx), app, false)
	var out languageRepo
	if err == nil && reason == "" {
		out, err = languageSnapshot(ctx, gs, t)
	}
	switch {
	case err != nil:
		rt.logger.Warn("api: language versions: read repository failed", slog.String("name", app), slog.String("error", err.Error()))
		return fail(languageRepo{reason: languageUnreadable, failed: true})
	case reason == repoFixNoSource:
		return languageRepo{read: true, reason: reason}
	case reason != "":
		return fail(languageRepo{reason: reason})
	}
	rt.cacheLanguageRepo(base, key, out)
	return out
}

var languageStatusRank = map[string]int{
	langeol.StatusExpired: 0, langeol.StatusEnding: 1, langeol.StatusUnknown: 2, langeol.StatusSupported: 3,
}

// describeLanguages judges findings. Nothing found is "unknown", never fine.
func (rt *Router) describeLanguages(ctx context.Context, app string, findings []langeol.Finding, note string) languageApp {
	table, now := langeol.Shipped(), time.Now()
	warn := rt.runtimeSettings.Int(ctx, runtimesettings.KeyLanguageVersionWarnDays)
	out := languageApp{App: app, Status: langeol.StatusUnknown, Runtimes: []languageRuntime{}, Notes: []string{}}
	if note != "" {
		out.Notes = append(out.Notes, note)
	}
	for i, f := range findings {
		p, _ := table.Product(f.Product)
		cycle, _ := p.Cycle(f.Cycle)
		status, ends := table.Judge(f.Product, f.Cycle, now, warn)
		targets := []string{}
		if status == langeol.StatusExpired || status == langeol.StatusEnding {
			targets = append(targets, table.Targets(f.Product, f.Cycle, now, warn)...)
		}
		out.Runtimes = append(out.Runtimes, languageRuntime{
			Product: f.Product, Name: p.Name, Version: f.Version, Cycle: f.Cycle, Status: status, EndsOn: ends,
			Expected: cycle.Expected, AtLeast: cycle.MinEnd != "", Source: f.Source, Where: f.Where, DatesFrom: p.Source, Targets: targets,
		})
		if i == 0 || languageStatusRank[status] < languageStatusRank[out.Status] {
			out.Status = status
		}
	}
	// A base system alone says nothing about the language on top of it.
	if !hasLanguage(findings) && out.Status == langeol.StatusSupported {
		out.Status = langeol.StatusUnknown
	}
	slices.SortStableFunc(out.Runtimes, func(a, b languageRuntime) int { return languageStatusRank[a.Status] - languageStatusRank[b.Status] })
	return out
}

// hasLanguage reports whether anything but a base system was found.
func hasLanguage(groups ...[]langeol.Finding) bool {
	return slices.ContainsFunc(slices.Concat(groups...), func(f langeol.Finding) bool {
		return f.Product != langeol.Debian && f.Product != langeol.Alpine
	})
}

// languageFleet covers only apps the caller may read, so counts name nothing hidden.
func (rt *Router) languageFleet(r *http.Request, fetchRepos bool) (languageFleetResource, error) {
	ctx := r.Context()
	table := langeol.Shipped()
	out := languageFleetResource{
		Items: []languageApp{}, CheckedOn: table.CheckedOn(), MaxPick: rt.bulkLimit(ctx, runtimesettings.KeyBulkMaxApps),
		Stale: table.Stale(time.Now(), rt.runtimeSettings.Int(ctx, runtimesettings.KeyLanguageVersionStaleDays)),
	}
	all, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return out, fmt.Errorf("list apps: %w", err)
	}
	byName := map[string]store.DesiredService{}
	var names []string
	for _, s := range all {
		if s.Kind != store.KindBuildOnly {
			byName[s.Name], names = s, append(names, s.Name)
		}
	}
	slices.Sort(names)
	names = rt.visibleApps(r, names)
	// Longest unchecked first, so a small budget reaches every app in turn.
	slices.SortStableFunc(names, func(a, b string) int {
		return rt.languageVersions.lastChecked(a).Compare(rt.languageVersions.lastChecked(b))
	})

	// Resolved once, before the workers: a caller record is not safe to share between them.
	readable := rt.allowedApps(r, AbilityReadSensitive, names)
	sources := rt.languageSourceApps(ctx)

	bounded, cancel := context.WithTimeout(ctx, rt.languageSeconds(ctx, runtimesettings.KeyLanguageVersionListTimeout))
	defer cancel()
	maxFailures := int32(rt.runtimeSettings.Int(ctx, runtimesettings.KeyLanguageVersionMaxFailures)) //nolint:gosec // range checked setting
	sem := make(chan struct{}, max(1, rt.runtimeSettings.Int(ctx, runtimesettings.KeyLanguageVersionListParallel)))
	items := make([]languageApp, len(names))
	var failures atomic.Int32
	var wg sync.WaitGroup
	for i, name := range names {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			fetch := fetchRepos && bounded.Err() == nil && failures.Load() < maxFailures
			var failed bool
			noSource := sources != nil && !sources[name]
			items[i], failed = rt.languageFleetItem(bounded, r, byName[name], slices.Contains(readable, name), noSource, fetch)
			if failed {
				failures.Add(1)
			}
		}()
	}
	wg.Wait()

	slices.SortFunc(items, func(a, b languageApp) int {
		return cmp.Or(languageStatusRank[a.Status]-languageStatusRank[b.Status], strings.Compare(a.App, b.App))
	})
	for _, item := range items {
		switch item.Status {
		case langeol.StatusExpired:
			out.Expired++
		case langeol.StatusEnding:
			out.Ending++
		case langeol.StatusUnknown:
			out.Unknown++
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// languageFleetItem reads one app, and its repository only when the image and build
// record name no language and the caller may read the app's sensitive data.
func (rt *Router) languageFleetItem(wait context.Context, r *http.Request, svc store.DesiredService, readable, noSource, fetch bool) (languageApp, bool) {
	ctx := r.Context()
	env, record, ref, note := rt.languageImageFindings(ctx, svc)
	var repo languageRepo
	if !hasLanguage(env, record, ref) {
		switch {
		case !readable:
		case noSource:
			repo = languageRepo{read: true, reason: repoFixNoSource}
		default:
			repo = rt.languageRepoRead(wait, r, svc.Name, fetch)
		}
		if !repo.read {
			note = languageNoteRepoSkipped
		}
	}
	return rt.describeLanguages(ctx, svc.Name, langeol.Merge(env, record, ref, repo.findings()), note), repo.failed
}

// handleListLanguageVersions handles GET /api/v1/updates/language-versions.
func (rt *Router) handleListLanguageVersions(w http.ResponseWriter, r *http.Request) {
	out, err := rt.languageFleet(r, true)
	if err != nil {
		rt.internalError(w, "api: list language versions failed", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// languageSourceApps names the apps with a git source, or nil when that is unknown and each app must be asked.
func (rt *Router) languageSourceApps(ctx context.Context) map[string]bool {
	if rt.gitSources == nil {
		return nil
	}
	list, err := rt.gitSources.ListGitSources(ctx)
	if err != nil {
		rt.logger.Warn("api: language versions: list git sources failed", slog.String("error", err.Error()))
		return nil
	}
	out := make(map[string]bool, len(list))
	for _, s := range list {
		out[s.ServiceName] = true
	}
	return out
}

// languageVersionAttentionItems is one item per language past end of life. It reads
// no repository, so polling the feed never calls a git provider.
func (rt *Router) languageVersionAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if !hasAbility(abilities, AbilityRead) {
		return nil
	}
	fleet, err := rt.languageFleet(r, false)
	if err != nil {
		rt.logger.Warn("api: attention feed: language versions failed", slog.String("error", err.Error()))
		return nil
	}
	apps := map[string][]string{}
	display := map[string]string{}
	for _, a := range fleet.Items {
		for _, rn := range a.Runtimes {
			if rn.Status == langeol.StatusExpired && !slices.Contains(apps[rn.Product], a.App) {
				apps[rn.Product], display[rn.Product] = append(apps[rn.Product], a.App), rn.Name
			}
		}
	}
	var items []attention.Item
	for _, product := range slices.Sorted(maps.Keys(apps)) {
		names := apps[product]
		slices.Sort(names)
		detail := fmt.Sprintf("Apps on a %s version that gets no more security fixes: %s", display[product], strings.Join(names, ", "))
		item := feedItem(attention.Warning, attention.KindLanguageEOL, product, detail,
			map[string]string{"product": display[product], "count": strconv.Itoa(len(names)), "names": strings.Join(names, ",")})
		item.Title = display[product] + " past its end of life"
		item.Action = "Review the change and open a pull request"
		item.Link = "/update-center"
		items = append(items, item)
	}
	return items
}
