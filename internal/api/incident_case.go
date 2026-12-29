package api

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

const incidentCaseSchema = "levelrail.eval-case/v1"

// incidentCase is a resolved incident as a shareable test case: no names, addresses, authors or clock times.
type incidentCase struct {
	Schema          string              `json:"schema"`
	Source          string              `json:"source"`
	Impact          string              `json:"impact,omitempty"`
	Title           string              `json:"title"`
	DurationSeconds int64               `json:"duration_seconds"`
	Events          []incidentCaseEvent `json:"events"`
	Alerts          []incidentCaseAlert `json:"alerts"`
	Expected        *incidentCaseAnswer `json:"expected,omitempty"`
}

type incidentCaseEvent struct {
	OffsetSeconds int64  `json:"offset_seconds"`
	Status        string `json:"status"`
	Note          string `json:"note,omitempty"`
}

type incidentCaseAlert struct {
	Kind              string `json:"kind"`
	Ref               string `json:"ref"`
	DownOffsetSeconds *int64 `json:"down_offset_seconds,omitempty"`
	UpOffsetSeconds   *int64 `json:"up_offset_seconds,omitempty"`
}

type incidentCaseAnswer struct {
	Summary     string   `json:"summary,omitempty"`
	Impact      string   `json:"impact,omitempty"`
	RootCause   string   `json:"root_cause,omitempty"`
	Resolution  string   `json:"resolution,omitempty"`
	ActionItems []string `json:"action_items,omitempty"`
}

var (
	caseEmail = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	caseIPv4  = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	caseIPv6  = regexp.MustCompile(`\b(?:[0-9A-Fa-f]{1,4}:){3,7}[0-9A-Fa-f]{1,4}\b|\b[0-9A-Fa-f]{1,4}(?::[0-9A-Fa-f]{1,4})*::(?:[0-9A-Fa-f]{1,4}(?::[0-9A-Fa-f]{1,4})*)?`)
	caseHost  = regexp.MustCompile(`\b(?:[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?\.)+[A-Za-z]{2,}\b`)
)

// caseMasker swaps each identifier for a stable placeholder, so the same thing stays the same thing.
type caseMasker struct {
	names  []caseName
	seen   map[string]string
	counts map[string]int
}

type caseName struct {
	kind string
	re   *regexp.Regexp
	size int
}

func newCaseMasker(names map[string]string) *caseMasker {
	// ref: 0528b359637c
	m := &caseMasker{seen: map[string]string{}, counts: map[string]int{}}
	for name, kind := range names {
		if name != "" {
			m.names = append(m.names, caseName{kind: kind, size: len(name), re: caseNameRegexp(name)})
		}
	}
	// Longest first, so "shop-api" is not split by an app called "shop".
	slices.SortFunc(m.names, func(a, b caseName) int {
		if a.size != b.size {
			return b.size - a.size
		}
		return strings.Compare(a.re.String(), b.re.String())
	})
	return m
}

// caseNameRegexp bounds a name only where it ends in an ASCII word character: \b never matches
// next to punctuation or an accented letter, which would let the name through.
func caseNameRegexp(name string) *regexp.Regexp {
	pattern := regexp.QuoteMeta(name)
	if isWordByte(name[0]) {
		pattern = `\b` + pattern
	}
	if isWordByte(name[len(name)-1]) {
		pattern += `\b`
	}
	return regexp.MustCompile(`(?i)` + pattern)
}

func isWordByte(b byte) bool {
	return b == '_' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func (m *caseMasker) placeholder(kind, value string) string {
	key := kind + " " + strings.ToLower(value)
	if p, ok := m.seen[key]; ok {
		return p
	}
	m.counts[kind]++
	p := fmt.Sprintf("<%s-%d>", kind, m.counts[kind])
	m.seen[key] = p
	return p
}

func (m *caseMasker) text(s string) string {
	s = secretmask.RedactText(secretmask.Mask(s))
	replace := func(re *regexp.Regexp, kind string) {
		s = re.ReplaceAllStringFunc(s, func(v string) string { return m.placeholder(kind, v) })
	}
	replace(caseEmail, "email")
	replace(caseHost, "host")
	replace(caseIPv4, "ip")
	replace(caseIPv6, "ip")
	for _, n := range m.names {
		replace(n.re, n.kind)
	}
	return s
}

// buildIncidentCase turns one incident's records into a case; postmortem may be nil.
func buildIncidentCase(inc store.InternalStatusIncident, entries []store.IncidentTimelineEntry, links []store.StatusIncidentLink, pm *store.IncidentPostmortem, m *caseMasker) incidentCase {
	offset := func(t time.Time) int64 { return int64(t.Sub(inc.StartsAt).Seconds()) }
	out := incidentCase{
		Schema: incidentCaseSchema, Source: inc.Source, Impact: inc.Impact, Title: m.text(inc.Title),
		Events: []incidentCaseEvent{}, Alerts: []incidentCaseAlert{},
	}
	if inc.InternalResolvedAt != nil {
		out.DurationSeconds = offset(*inc.InternalResolvedAt)
	}
	for _, e := range entries {
		out.Events = append(out.Events, incidentCaseEvent{OffsetSeconds: offset(e.CreatedAt), Status: e.Status, Note: m.text(e.Body)})
	}
	for _, a := range postmortemAlerts(inc, links) {
		alert := incidentCaseAlert{Kind: a.Kind, Ref: m.placeholder("ref", a.Ref)}
		if a.DownAt != nil {
			v := offset(*a.DownAt)
			alert.DownOffsetSeconds = &v
		}
		if a.UpAt != nil {
			v := offset(*a.UpAt)
			alert.UpOffsetSeconds = &v
		}
		out.Alerts = append(out.Alerts, alert)
	}
	if pm != nil {
		ans := &incidentCaseAnswer{Summary: m.text(pm.Summary), Impact: m.text(pm.Impact), RootCause: m.text(pm.RootCause), Resolution: m.text(pm.Resolution)}
		for _, item := range pm.ActionItems {
			ans.ActionItems = append(ans.ActionItems, m.text(item))
		}
		out.Expected = ans
	}
	return out
}

// incidentCaseNames lists every app, database, node, monitor, project and user name, to mask them wherever free text mentions one.
func (rt *Router) incidentCaseNames(r *http.Request) (map[string]string, error) {
	names := map[string]string{}
	apps, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	for _, a := range apps {
		names[a.Name] = "app"
		for _, d := range a.Domains {
			names[d] = "host"
		}
	}
	dbs, err := rt.databases.ListDesiredDatabases(r.Context())
	if err != nil {
		return nil, fmt.Errorf("list databases: %w", err)
	}
	for _, d := range dbs {
		names[d.Name] = "db"
	}
	if rt.nodes != nil {
		nodes, err := rt.nodes.ListNodes(r.Context())
		if err != nil {
			return nil, fmt.Errorf("list nodes: %w", err)
		}
		for _, n := range nodes {
			names[n.Name] = "node"
		}
	}
	if rt.monitors != nil {
		monitors, err := rt.monitors.List(r.Context())
		if err != nil {
			return nil, fmt.Errorf("list monitors: %w", err)
		}
		for _, mon := range monitors {
			names[mon.Name] = "monitor"
		}
	}
	projects, err := rt.projects.ListProjects(r.Context())
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	for _, p := range projects {
		names[p.Name] = "project"
	}
	users, err := rt.auth.ListUsers(r.Context())
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	for _, u := range users {
		names[u.DisplayName] = "user"
		names[u.Email] = "email"
	}
	return names, nil
}

// handleGetIncidentCase returns the case view of one incident.
func (rt *Router) handleGetIncidentCase(w http.ResponseWriter, r *http.Request) {
	pm, inc, ok := rt.postmortemReady(w, r)
	if !ok {
		return
	}
	if inc.InternalState != store.IncidentStateResolved {
		writeError(w, http.StatusConflict, "resolve the incident before exporting it as a test case")
		return
	}
	entries, err := rt.incidents.ListIncidentTimeline(r.Context(), inc.ID)
	if err != nil {
		rt.internalError(w, "api: load incident timeline failed", err)
		return
	}
	links, err := pm.ListStatusIncidentLinks(r.Context(), inc.ID)
	if err != nil {
		rt.internalError(w, "api: load incident links failed", err)
		return
	}
	var review *store.IncidentPostmortem
	p, err := pm.GetIncidentPostmortem(r.Context(), inc.ID)
	switch {
	case err == nil:
		review = &p
	case !errors.Is(err, store.ErrIncidentPostmortemNotFound):
		rt.internalError(w, "api: load incident postmortem failed", err)
		return
	}
	names, err := rt.incidentCaseNames(r)
	if err != nil {
		rt.internalError(w, "api: load names to mask failed", err)
		return
	}
	writeJSON(w, http.StatusOK, buildIncidentCase(inc, entries, links, review, newCaseMasker(names)))
}
