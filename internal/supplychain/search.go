package supplychain

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Search kinds.
const (
	SearchPackage  = "package"
	SearchAdvisory = "advisory"
)

// Reasons an app is missing from, or only partly covered by, a search.
const (
	UnsearchedNoSBOM      = "no_sbom"
	UnsearchedPending     = "pending_index"
	UnsearchedNotScanned  = "not_scanned"
	UnsearchedPartialScan = "partial_scan"
	UnsearchedTruncated   = "truncated_index"
	UnsearchedUnindexable = "unindexable_sbom"
)

// maxIndexFailures is how often indexing one SBOM is tried; a document that cannot be parsed uses them all at once.
const maxIndexFailures = 3

// Finding index states.
const (
	findingsNone = iota
	findingsFull
	findingsPartial
)

const (
	maxQueryLen         = 200
	maxAdvisoriesPerHit = 25
	// Seeds used only when no runtime settings reader is wired.
	defaultSearchMaxResults = 200
	defaultSearchBackfill   = 25
	defaultIndexMaxEntries  = 20000
	defaultIndexKeep        = 3
)

var advisoryID = regexp.MustCompile(`(?i)^(CVE-\d{4}-\d+|GHSA(-[0-9a-z]{4}){3}|(GO|PYSEC|RUSTSEC|MAL)-\d{4}-\d+|(DSA|DLA|USN)-\d+-\d+|(RHSA|ELSA|ALSA)-\d{4}:\d+|ALAS(2|2023)?-\d{4}-\d+|TEMP(-[0-9a-z]+)+)$`)

// SearchQuery asks which running apps contain a package or an advisory.
type SearchQuery struct {
	Term string
	// Kind is SearchPackage, SearchAdvisory or empty to detect it from Term.
	Kind    string
	Version string
	// Limit lowers the configured result cap; 0 means the cap.
	Limit int
	// Visible restricts the search to these apps; nil means every app, empty means none.
	Visible []string
}

// SearchAdvisoryRef is one finding that touches a matched package.
type SearchAdvisoryRef struct {
	ID           string `json:"id"`
	Severity     string `json:"severity,omitempty"`
	FixedVersion string `json:"fixed_version,omitempty"`
}

// SearchMatch is one package of one running app.
type SearchMatch struct {
	App          string `json:"app"`
	DeploymentID string `json:"deployment_id"`
	// Package and Version are empty when an older scan kept only the advisory ID.
	Package       string              `json:"package,omitempty"`
	Version       string              `json:"version,omitempty"`
	Type          string              `json:"type,omitempty"`
	FixedVersions []string            `json:"fixed_versions"`
	Advisories    []SearchAdvisoryRef `json:"advisories"`
}

// UnsearchedApp is a running app the answer does not fully cover.
type UnsearchedApp struct {
	App    string `json:"app"`
	Reason string `json:"reason"`
}

// SearchCoverage says how much of the visible fleet the answer covers.
type SearchCoverage struct {
	RunningApps     int             `json:"running_apps"`
	SearchedApps    int             `json:"searched_apps"`
	UnsearchedTotal int             `json:"unsearched_total"`
	Unsearched      []UnsearchedApp `json:"unsearched"`
}

// SearchResult is the answer to a SearchQuery.
type SearchResult struct {
	Query     string         `json:"query"`
	Kind      string         `json:"kind"`
	Version   string         `json:"version,omitempty"`
	Matches   []SearchMatch  `json:"matches"`
	Truncated bool           `json:"truncated"`
	Limit     int            `json:"limit"`
	Coverage  SearchCoverage `json:"coverage"`
}

// ServingRelease is the release a running app serves and the record that describes it.
type ServingRelease struct {
	App       string
	AttemptID string
	// RecordID is the attempt whose SBOM describes the serving image, empty when none does.
	RecordID string
}

// IndexState says what is indexed for one record.
type IndexState struct {
	Packages          bool
	Findings          int
	PackagesTruncated bool
	FindingsTruncated bool
	// FindingsAt is the scan time the indexed findings came from.
	FindingsAt string
	Failures   int
}

// FindingsIndex is the findings of one scan, to index.
type FindingsIndex struct {
	Vulns     []Vuln
	State     int
	Truncated bool
	ScannedAt time.Time
}

// IndexedPackage is one matching row of the package index.
type IndexedPackage struct{ AttemptID, Name, Version, Type string }

// IndexedFinding is one row of the findings index.
type IndexedFinding struct{ AttemptID, ID, Package, Version, FixedVersion, Severity string }

// SearchStore keeps the package and findings index; *SQLStore satisfies it.
type SearchStore interface {
	// ServingReleases lists every app that is not suspended and has a succeeded deploy.
	ServingReleases(ctx context.Context) ([]ServingRelease, error)
	IndexStates(ctx context.Context, attemptIDs []string) (map[string]IndexState, error)
	IndexPackages(ctx context.Context, app, attemptID string, pkgs []Package, truncated bool) error
	IndexFindings(ctx context.Context, app, attemptID string, in FindingsIndex) error
	MarkIndexFailed(ctx context.Context, app, attemptID string, failures int) error
	PruneIndex(ctx context.Context, serving map[string]string, keep int) error
	FindPackages(ctx context.Context, attemptIDs []string, name, version string, limit int) ([]IndexedPackage, error)
	FindAdvisory(ctx context.Context, attemptIDs []string, id, version string, limit int) ([]IndexedFinding, error)
	PackageFindings(ctx context.Context, attemptID, name string, limit int) ([]IndexedFinding, error)
}

func (s *Service) liveInt(ctx context.Context, key string, fallback int) int {
	// ref: db7bc278101a
	if s.deps.Live == nil {
		return fallback
	}
	return s.deps.Live.Int(ctx, key)
}

// indexPackages adds a record's packages to the search index; failures are logged since search can rebuild them.
func (s *Service) indexPackages(ctx context.Context, app, attemptID string, pkgs []Package) error {
	if s.deps.Search == nil || attemptID == "" {
		return nil
	}
	limit := s.liveInt(ctx, runtimesettings.KeySCSearchIndexMaxEntries, defaultIndexMaxEntries)
	truncated := len(pkgs) > limit
	if truncated {
		pkgs = pkgs[:limit]
	}
	return s.deps.Search.IndexPackages(ctx, app, attemptID, pkgs, truncated)
}

func (s *Service) pruneIndex(ctx context.Context, serving map[string]string) error {
	if s.deps.Search == nil || len(serving) == 0 {
		return nil
	}
	return s.deps.Search.PruneIndex(ctx, serving, s.liveInt(ctx, runtimesettings.KeySCSearchIndexKeep, defaultIndexKeep))
}

// pruneApp bounds the index of one app after a new release was indexed.
func (s *Service) pruneApp(ctx context.Context, app string) error {
	if s.deps.Search == nil {
		return nil
	}
	rels, err := s.deps.Search.ServingReleases(ctx)
	if err != nil {
		return err
	}
	record := ""
	for _, r := range rels {
		if r.App == app {
			record = r.RecordID
		}
	}
	return s.pruneIndex(ctx, map[string]string{app: record})
}

func (s *Service) indexFindings(ctx context.Context, app, attemptID string, scannedAt time.Time, scan *ScanSummary) error {
	if s.deps.Search == nil || attemptID == "" || scan == nil {
		return nil
	}
	vulns, state := scan.All, findingsFull
	if vulns == nil && scan.Counts.Total() > 0 {
		vulns, state = storedFindings(scan), findingsPartial
	}
	limit := s.liveInt(ctx, runtimesettings.KeySCSearchIndexMaxEntries, defaultIndexMaxEntries)
	truncated := len(vulns) > limit
	if truncated {
		vulns = vulns[:limit]
	}
	return s.deps.Search.IndexFindings(ctx, app, attemptID, FindingsIndex{Vulns: vulns, State: state, Truncated: truncated, ScannedAt: scannedAt})
}

// storedFindings rebuilds what a stored record keeps: the top findings in full, the other gating ones by ID.
func storedFindings(scan *ScanSummary) []Vuln {
	out := append([]Vuln(nil), scan.Top...)
	known := map[string]bool{}
	for _, v := range scan.Top {
		known[v.ID] = true
	}
	for _, g := range scan.Gating {
		if !known[g.ID] {
			known[g.ID] = true
			out = append(out, Vuln{ID: g.ID, Severity: g.Severity})
		}
	}
	return out
}

func findingsStale(rec Record, st IndexState) bool {
	return rec.Scan != nil && (st.Findings == findingsNone || st.FindingsAt != fmtTime(rec.ScannedAt))
}

// backfill indexes what is missing for rec and reports whether it read an SBOM document.
// The caller holds backfillMu.
func (s *Service) backfill(ctx context.Context, rec Record, st IndexState, budget int) (bool, error) {
	if findingsStale(rec, st) {
		if err := s.indexFindings(ctx, rec.App, rec.AttemptID, rec.ScannedAt, rec.Scan); err != nil {
			return false, err
		}
	}
	if st.Packages || st.Failures >= maxIndexFailures || budget <= 0 {
		return false, nil
	}
	data, err := s.fs.Read(rec.App, rec.AttemptID)
	if errors.Is(err, ErrNotFound) {
		return false, ErrNoSBOM
	}
	if err != nil {
		return true, s.indexFailed(ctx, rec, 1, err)
	}
	_, pkgs, err := ParseSBOM(data)
	if err != nil {
		return true, s.indexFailed(ctx, rec, maxIndexFailures, err)
	}
	if err := s.indexPackages(ctx, rec.App, rec.AttemptID, pkgs); err != nil {
		return true, s.indexFailed(ctx, rec, 1, err)
	}
	return true, nil
}

// indexFailed records the failure unless the request itself was canceled, and returns the cause.
func (s *Service) indexFailed(ctx context.Context, rec Record, failures int, cause error) error {
	if ctx.Err() != nil {
		return cause
	}
	if err := s.deps.Search.MarkIndexFailed(ctx, rec.App, rec.AttemptID, failures); err != nil {
		return errors.Join(cause, err)
	}
	return cause
}

func normalizeQuery(q SearchQuery) (SearchQuery, error) {
	q.Term, q.Version = strings.TrimSpace(q.Term), strings.TrimSpace(q.Version)
	if q.Term == "" {
		return q, fmt.Errorf("%w: a package name or advisory id is required", ErrInvalid)
	}
	if len(q.Term) > maxQueryLen || len(q.Version) > maxQueryLen {
		return q, fmt.Errorf("%w: query is longer than %d characters", ErrInvalid, maxQueryLen)
	}
	switch q.Kind {
	case SearchPackage, SearchAdvisory:
	case "":
		q.Kind = SearchPackage
		if advisoryID.MatchString(q.Term) {
			q.Kind = SearchAdvisory
		}
	default:
		return q, fmt.Errorf("%w: kind must be %s or %s", ErrInvalid, SearchPackage, SearchAdvisory)
	}
	return q, nil
}

// Search answers which running apps, among q.Visible, contain a package or an advisory.
func (s *Service) Search(ctx context.Context, q SearchQuery) (SearchResult, error) {
	q, err := normalizeQuery(q)
	if err != nil {
		return SearchResult{}, err
	}
	if s.deps.Search == nil {
		return SearchResult{}, errors.New("supplychain: search is not configured")
	}
	limit := s.liveInt(ctx, runtimesettings.KeySCSearchMaxResults, defaultSearchMaxResults)
	if q.Limit > 0 && q.Limit < limit {
		limit = q.Limit
	}
	out := SearchResult{Query: q.Term, Kind: q.Kind, Version: q.Version, Limit: limit, Matches: []SearchMatch{}, Coverage: SearchCoverage{Unsearched: []UnsearchedApp{}}}
	ids, appOf, err := s.searchable(ctx, q, &out.Coverage, limit)
	if err != nil {
		return SearchResult{}, err
	}
	if q.Kind == SearchAdvisory {
		err = s.matchAdvisory(ctx, q, ids, appOf, &out)
	} else {
		err = s.matchPackage(ctx, q, ids, appOf, &out)
	}
	if err != nil {
		return SearchResult{}, err
	}
	return out, nil
}

// searchable picks the visible serving releases, indexes missing ones within the budget and fills coverage.
func (s *Service) searchable(ctx context.Context, q SearchQuery, cov *SearchCoverage, limit int) ([]string, map[string][]ServingRelease, error) {
	all, err := s.deps.Search.ServingReleases(ctx)
	if err != nil {
		return nil, nil, err
	}
	var visible map[string]bool
	if q.Visible != nil {
		visible = make(map[string]bool, len(q.Visible))
		for _, a := range q.Visible {
			visible[a] = true
		}
	}
	var rels []ServingRelease
	var recordIDs []string
	for _, r := range all {
		if visible != nil && !visible[r.App] {
			continue
		}
		rels = append(rels, r)
		if r.RecordID != "" {
			recordIDs = append(recordIDs, r.RecordID)
		}
	}
	sort.Slice(rels, func(i, j int) bool { return rels[i].App < rels[j].App })
	// One search at a time indexes; the others answer from what is there and report the rest as pending.
	indexing := s.backfillMu.TryLock()
	if indexing {
		defer s.backfillMu.Unlock()
	}
	states, err := s.deps.Search.IndexStates(ctx, recordIDs)
	if err != nil {
		return nil, nil, err
	}
	recs, err := s.deps.Store.RecordsByAttempt(ctx, recordIDs)
	if err != nil {
		return nil, nil, err
	}
	budget := s.liveInt(ctx, runtimesettings.KeySCSearchBackfill, defaultSearchBackfill)
	touched := map[string]string{}
	skip := func(app, reason string) {
		cov.UnsearchedTotal++
		if len(cov.Unsearched) < limit {
			cov.Unsearched = append(cov.Unsearched, UnsearchedApp{App: app, Reason: reason})
		}
	}
	cov.RunningApps = len(rels)
	var ids []string
	appOf := map[string][]ServingRelease{}
	for _, r := range rels {
		rec, ok := recs[r.RecordID]
		if r.RecordID == "" || !ok {
			skip(r.App, UnsearchedNoSBOM)
			continue
		}
		st := states[r.RecordID]
		missing := false
		if indexing && (findingsStale(rec, st) || (!st.Packages && st.Failures < maxIndexFailures && budget > 0)) {
			read, berr := s.backfill(ctx, rec, st, budget)
			if read {
				budget--
			}
			if berr != nil {
				missing = errors.Is(berr, ErrNoSBOM)
				if !missing {
					s.log.Warn("supplychain: index release failed", slog.String("app", r.App), slog.String("attempt_id", r.RecordID), slog.String("error", berr.Error()))
				}
			}
			next, err := s.deps.Search.IndexStates(ctx, []string{r.RecordID})
			if err != nil {
				return nil, nil, err
			}
			st = next[r.RecordID]
			touched[r.App] = r.RecordID
		}
		reason, searchable := coverageOf(q.Kind, rec, st, missing)
		if reason == "" {
			cov.SearchedApps++
		} else {
			skip(r.App, reason)
		}
		if !searchable {
			continue
		}
		if len(appOf[r.RecordID]) == 0 {
			ids = append(ids, r.RecordID)
		}
		appOf[r.RecordID] = append(appOf[r.RecordID], r)
	}
	if err := s.pruneIndex(ctx, touched); err != nil {
		s.log.Warn("supplychain: prune search index failed", slog.String("error", err.Error()))
	}
	return ids, appOf, nil
}

// coverageOf says why a release is not fully covered ("" when it is) and whether its index can be searched.
func coverageOf(kind string, rec Record, st IndexState, missingSBOM bool) (string, bool) {
	unindexed := func() string {
		switch {
		case missingSBOM:
			return UnsearchedNoSBOM
		case st.Failures >= maxIndexFailures:
			return UnsearchedUnindexable
		}
		return UnsearchedPending
	}
	if kind == SearchPackage {
		switch {
		case !st.Packages:
			return unindexed(), false
		case st.PackagesTruncated:
			return UnsearchedTruncated, true
		}
		return "", true
	}
	switch {
	case st.Findings == findingsNone && rec.Scan == nil:
		return UnsearchedNotScanned, false
	case st.Findings == findingsNone:
		return UnsearchedPending, false
	case findingsStale(rec, st):
		return UnsearchedPending, true
	case st.Findings == findingsPartial:
		return UnsearchedPartialScan, true
	case st.FindingsTruncated:
		return UnsearchedTruncated, true
	}
	return "", true
}

func (s *Service) matchPackage(ctx context.Context, q SearchQuery, ids []string, appOf map[string][]ServingRelease, out *SearchResult) error {
	rows, err := s.deps.Search.FindPackages(ctx, ids, q.Term, q.Version, out.Limit+1)
	if err != nil {
		return err
	}
	for _, p := range rows {
		for _, rel := range appOf[p.AttemptID] {
			out.Matches = append(out.Matches, SearchMatch{App: rel.App, DeploymentID: rel.AttemptID, Package: p.Name, Version: p.Version, Type: p.Type})
		}
	}
	trimMatches(out)
	recordOf := map[string]string{}
	for id, rels := range appOf {
		for _, rel := range rels {
			recordOf[rel.App] = id
		}
	}
	for i := range out.Matches {
		m := &out.Matches[i]
		found, err := s.deps.Search.PackageFindings(ctx, recordOf[m.App], m.Package, maxAdvisoriesPerHit*4)
		if err != nil {
			return err
		}
		for _, f := range found {
			if f.Version == "" || m.Version == "" || f.Version == m.Version {
				addAdvisory(m, f)
			}
		}
	}
	return nil
}

func (s *Service) matchAdvisory(ctx context.Context, q SearchQuery, ids []string, appOf map[string][]ServingRelease, out *SearchResult) error {
	rows, err := s.deps.Search.FindAdvisory(ctx, ids, q.Term, q.Version, out.Limit+1)
	if err != nil {
		return err
	}
	for _, f := range rows {
		for _, rel := range appOf[f.AttemptID] {
			m := SearchMatch{App: rel.App, DeploymentID: rel.AttemptID, Package: f.Package, Version: f.Version}
			addAdvisory(&m, f)
			out.Matches = append(out.Matches, m)
		}
	}
	trimMatches(out)
	return nil
}

func trimMatches(out *SearchResult) {
	sort.SliceStable(out.Matches, func(i, j int) bool {
		a, b := out.Matches[i], out.Matches[j]
		if a.App != b.App {
			return a.App < b.App
		}
		if a.Package != b.Package {
			return a.Package < b.Package
		}
		return a.Version < b.Version
	})
	if len(out.Matches) > out.Limit {
		out.Matches, out.Truncated = out.Matches[:out.Limit], true
	}
	for i := range out.Matches {
		if out.Matches[i].Advisories == nil {
			out.Matches[i].Advisories = []SearchAdvisoryRef{}
		}
		if out.Matches[i].FixedVersions == nil {
			out.Matches[i].FixedVersions = []string{}
		}
	}
}

func addAdvisory(m *SearchMatch, f IndexedFinding) {
	if len(m.Advisories) >= maxAdvisoriesPerHit {
		return
	}
	m.Advisories = append(m.Advisories, SearchAdvisoryRef{ID: f.ID, Severity: f.Severity, FixedVersion: f.FixedVersion})
	if f.FixedVersion == "" {
		return
	}
	for _, v := range m.FixedVersions {
		if v == f.FixedVersion {
			return
		}
	}
	m.FixedVersions = append(m.FixedVersions, f.FixedVersion)
}
