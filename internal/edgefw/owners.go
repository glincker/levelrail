package edgefw

import (
	"maps"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/trafficclass"
)

// OwnerKind says what answers a host.
type OwnerKind string

// Owner kinds. Only app hosts may ever be shown to a caller limited to some apps.
const (
	OwnerApp      OwnerKind = "app"
	OwnerPlatform OwnerKind = "platform"
	OwnerDomain   OwnerKind = "domain"
	OwnerDirect   OwnerKind = "direct"
	OwnerUnknown  OwnerKind = "unknown"
	// OwnerOverflow holds configured hosts seen after the host cap was reached.
	OwnerOverflow OwnerKind = "overflow"
)

// Owner is what a configured host belongs to: an app name, or a platform part.
type Owner struct {
	Kind OwnerKind
	Name string
}

// Platform parts, the Name of an OwnerPlatform host.
const (
	PlatformDashboard  = "dashboard"
	PlatformRegistry   = "registry"
	PlatformStatusPage = "status_page"
	PlatformModels     = "models"
)

// Source narrows a view to one kind of traffic.
type Source string

// Sources. SourceAll adds everything up, Levelrail's own traffic included.
const (
	SourceAll      Source = ""
	SourceApps     Source = "apps"
	SourcePlatform Source = "platform"
	SourceOther    Source = "other"
)

// ValidSource reports whether s is a known source.
func ValidSource(s Source) bool {
	// ref: 735717d54eb7
	return s == SourceAll || s == SourceApps || s == SourcePlatform || s == SourceOther
}

// Holds reports whether traffic of kind k belongs to s.
func (s Source) Holds(k OwnerKind) bool {
	switch s {
	case SourceApps:
		return k == OwnerApp || k == OwnerDomain || k == OwnerOverflow
	case SourcePlatform:
		return k == OwnerPlatform
	case SourceOther:
		return k == OwnerDirect || k == OwnerUnknown
	}
	return true
}

// SetOwners publishes which configured host belongs to what. A host that left or
// changed hands loses its counters, so the new owner never sees the old rows.
func (s *Stats) SetOwners(owners map[string]Owner) {
	next := make(map[string]Owner, len(owners))
	for h, o := range owners {
		if h = normalHost(h); h != "" {
			next[h] = o
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, sc := range s.hosts {
		if o, ok := next[key]; !ok || o != sc.owner {
			delete(s.hosts, key)
		}
	}
	s.owners = next
}

// Owners returns the published owners by host.
func (s *Stats) Owners() map[string]Owner {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return maps.Clone(s.owners)
}

func normalHost(h string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
}

// lookupOwner finds the configured host, exact or one-label wildcard, that covers host.
func lookupOwner(owners map[string]Owner, host string) (string, Owner, bool) {
	if o, ok := owners[host]; ok {
		return host, o, true
	}
	if i := strings.IndexByte(host, '.'); i > 0 {
		key := "*" + host[i:]
		if o, ok := owners[key]; ok {
			return key, o, true
		}
	}
	return "", Owner{}, false
}

func unclaimedKind(host string) OwnerKind {
	if _, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil || host == "" || host == "localhost" {
		return OwnerDirect
	}
	return OwnerUnknown
}

// scopeOf returns the counters o belongs under. Hosts nobody configured share one
// scope per kind, so made-up Host headers can neither grow memory nor push out a real host.
func (s *Stats) scopeOf(o Observation) *scope {
	host := strings.TrimSuffix(o.Host, ".")
	s.mu.RLock()
	key, owner, known := lookupOwner(s.owners, host)
	published := s.owners != nil
	kind := unclaimedKind(host)
	var sc *scope
	switch {
	case known:
		sc = s.hosts[key]
	case published:
		sc = s.shared[kind]
	default:
		key, owner = host, Owner{Kind: kind}
		sc = s.hosts[host]
	}
	s.mu.RUnlock()
	if sc != nil || (!published && host == "") {
		return sc
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if published && !known {
		return s.sharedLocked(kind)
	}
	if sc = s.hosts[key]; sc != nil {
		return sc
	}
	// The host may have changed hands between the two locks.
	if published {
		if cur, ok := s.owners[key]; !ok || cur != owner {
			return nil
		}
	}
	if !s.roomLocked(o.At) {
		if !published {
			return nil
		}
		return s.sharedLocked(OwnerOverflow)
	}
	sc = &scope{owner: owner}
	s.hosts[key] = sc
	return sc
}

func (s *Stats) sharedLocked(k OwnerKind) *scope {
	sc := s.shared[k]
	if sc == nil {
		sc = &scope{owner: Owner{Kind: k}}
		s.shared[k] = sc
	}
	return sc
}

// roomLocked makes room for one more host. When full it drops hosts idle past the
// chart window, at most once a minute so a full table stays cheap.
func (s *Stats) roomLocked(now time.Time) bool {
	limit := s.lim.MaxStatScopes
	if s.maxHosts != nil && (now.Sub(s.lastSweep) >= time.Minute || now.Before(s.lastSweep)) {
		s.liveMax = s.maxHosts()
	}
	if s.liveMax > 0 {
		limit = s.liveMax
	}
	if len(s.hosts) < limit {
		return true
	}
	if d := now.Sub(s.lastSweep); d >= 0 && d < time.Minute {
		return false
	}
	s.lastSweep = now
	cut := now.Unix()/60 - ringMinutes
	for key, sc := range s.hosts {
		sc.mu.Lock()
		idle := sc.last < cut
		sc.mu.Unlock()
		if idle {
			delete(s.hosts, key)
		}
	}
	return len(s.hosts) < limit
}

// SetMaxHosts installs a live source for the host cap, so a changed setting needs no restart.
func (s *Stats) SetMaxHosts(fn func() int) {
	s.mu.Lock()
	s.maxHosts = fn
	s.mu.Unlock()
}

// Filter picks the traffic a View adds up. Allow, when set, limits it to the apps the
// caller may see: every other host, Levelrail's own and unclaimed ones included, is left out.
type Filter struct {
	Host   string
	App    string
	Source Source
	Allow  func(app string) bool
}

func (f Filter) whole() bool {
	return f.Host == "" && f.App == "" && f.Source == SourceAll && f.Allow == nil
}

func (f Filter) holds(key string, o Owner) bool {
	if f.Allow != nil && (o.Kind != OwnerApp || !f.Allow(o.Name)) {
		return false
	}
	if f.Host != "" && key != f.Host {
		return false
	}
	if f.App != "" && (o.Kind != OwnerApp || o.Name != f.App) {
		return false
	}
	return f.Source.Holds(o.Kind)
}

// View reads the counters of every host a Filter picked.
type View struct{ scopes []*scope }

// View resolves f against the hosts seen so far.
func (s *Stats) View(f Filter) View {
	if f.whole() {
		return View{scopes: []*scope{&s.global}}
	}
	if f.Host != "" {
		f.Host = normalHost(f.Host)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var v View
	for key, sc := range s.hosts {
		if f.holds(key, sc.owner) {
			v.scopes = append(v.scopes, sc)
		}
	}
	for _, sc := range s.shared {
		if f.holds("", sc.owner) {
			v.scopes = append(v.scopes, sc)
		}
	}
	return v
}

// CacheOutcome is how the edge cache handled a request.
type CacheOutcome uint8

// Cache outcomes. CacheNone means the cache was not involved.
const (
	CacheNone CacheOutcome = iota
	CacheHit
	CacheStale
	CacheMiss
	CacheBypass
	cacheOutcomes
)

const classCount = int(trafficclass.Monitor) + 1

// Served is what became of a request after the firewall let it decide.
type Served struct {
	Class  trafficclass.Class
	Status int
	Cache  CacheOutcome
}

const (
	detailSlots   = 288
	detailSeconds = 300
)

// DetailStep is the granularity of Detail; align a window to it for exact sums.
const DetailStep = detailSeconds * time.Second

type detailBucket struct {
	slot         int64
	classes      [classCount]uint32
	cache        [cacheOutcomes]uint32
	client, serv uint32
}

func (b *detailBucket) add(o Observation) {
	if c := int(o.Served.Class); c < classCount {
		b.classes[c]++
	}
	if blocked(o.Outcome) {
		return
	}
	if o.Served.Cache < cacheOutcomes {
		b.cache[o.Served.Cache]++
	}
	switch {
	case o.Served.Status >= 500:
		b.serv++
	case o.Served.Status >= 400:
		b.client++
	}
}

func blocked(o Outcome) bool {
	return o == OutcomeDenied || o == OutcomeChallenged || o == OutcomeRateLimited
}

// Blocked sums the outcomes that never reached what the host serves.
func Blocked(t [OutcomeCount]uint64) uint64 {
	return t[OutcomeDenied] + t[OutcomeChallenged] + t[OutcomeRateLimited]
}

// Detail splits a view's requests by class, errors and cache result.
type Detail struct {
	Classes      [classCount]uint64
	ClientErrors uint64
	ServerErrors uint64
	// Cached came from the edge cache, Missed asked it and went to the app.
	Cached, Missed uint64
}

// Bots counts crawlers and other automated clients.
func (d Detail) Bots() uint64 { return d.Classes[trafficclass.Bot] }

// ClassCounts names every class, zero included.
func (d Detail) ClassCounts() map[string]uint64 {
	out := make(map[string]uint64, classCount)
	for i, n := range d.Classes {
		out[trafficclass.Class(i).String()] = n //nolint:gosec // i is below classCount
	}
	return out
}

// Detail sums the 5 minute buckets from from up to to.
func (v View) Detail(from, to time.Time) Detail {
	var d Detail
	first, last := from.Unix()/detailSeconds, to.Unix()/detailSeconds
	first = max(first, last-detailSlots+1)
	for _, sc := range v.scopes {
		sc.mu.Lock()
		for n := first; n <= last; n++ {
			b := &sc.detail[n%detailSlots]
			if b.slot != n {
				continue
			}
			for i, c := range b.classes {
				d.Classes[i] += uint64(c)
			}
			d.ClientErrors += uint64(b.client)
			d.ServerErrors += uint64(b.serv)
			d.Cached += uint64(b.cache[CacheHit]) + uint64(b.cache[CacheStale])
			d.Missed += uint64(b.cache[CacheMiss])
		}
		sc.mu.Unlock()
	}
	return d
}

// HostRow is one host's numbers in a breakdown. Host is empty for the shared kinds.
type HostRow struct {
	Host   string
	Owner  Owner
	Totals [OutcomeCount]uint64
	Detail Detail
}

// Breakdown lists every configured host f picks, quiet ones included, then the shared kinds that saw traffic.
func (s *Stats) Breakdown(f Filter, from, to time.Time) []HostRow {
	type entry struct {
		row HostRow
		sc  *scope
	}
	var picked []entry
	s.mu.RLock()
	for host, o := range s.owners {
		if f.holds(host, o) {
			picked = append(picked, entry{HostRow{Host: host, Owner: o}, s.hosts[host]})
		}
	}
	for _, sc := range s.shared {
		if f.holds("", sc.owner) {
			picked = append(picked, entry{HostRow{Owner: sc.owner}, sc})
		}
	}
	s.mu.RUnlock()
	out := make([]HostRow, 0, len(picked))
	for _, e := range picked {
		if e.sc != nil {
			v := View{scopes: []*scope{e.sc}}
			e.row.Totals, e.row.Detail = v.Totals(from, to), v.Detail(from, to)
		}
		out = append(out, e.row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Host != out[j].Host {
			return out[i].Host < out[j].Host
		}
		return out[i].Owner.Kind < out[j].Owner.Kind
	})
	return out
}
