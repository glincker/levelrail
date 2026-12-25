package edgefw

import (
	_ "embed"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

//go:embed scanner_paths.txt
var shippedScannerPaths string

// DefaultScannerPaths returns the shipped list of probe paths.
func DefaultScannerPaths() []string { return trafficpolicy.ParseBotList(shippedScannerPaths) }

// ScanMode is what happens to a client that behaves like a scanner.
type ScanMode string

// Scanner modes. Suggest only lists the client, block also bans it for a while.
const (
	ScanOff     ScanMode = "off"
	ScanSuggest ScanMode = "suggest"
	ScanBlock   ScanMode = "block"
)

// Why a client was flagged.
const (
	ScanKindProbe    = "probe_paths"
	ScanKindNotFound = "not_found_burst"
)

// BanReasonScanner marks a ban made by scanner detection in block mode.
const BanReasonScanner = "scanner"

const (
	scanMaxPaths  = 8
	scanMaxHosts  = 5
	scanMaxProbes = 64
	scanMaxUA     = 120
	scanKeep      = 24 * time.Hour
	scanMinPath   = 4
	scanMaxPath   = 128
)

// Suspect is one client flagged by scanner detection.
type Suspect struct {
	IP        netip.Addr `json:"ip"`
	Kind      string     `json:"kind"`
	Probes    int        `json:"probes"`
	NotFound  int        `json:"not_found"`
	Paths     []string   `json:"paths"`
	Hosts     []string   `json:"hosts"`
	UserAgent string     `json:"user_agent"`
	FirstSeen time.Time  `json:"first_seen"`
	LastSeen  time.Time  `json:"last_seen"`
}

type scanEntry struct {
	start   time.Time
	probed  []string
	flagged bool
	s       Suspect
}

// Scanners tracks probing clients in a capped table held in memory only.
type Scanners struct {
	mu    sync.Mutex
	lim   Limits
	seen  map[netip.Addr]*scanEntry
	muted map[netip.Addr]time.Time
}

// NewScanners builds an empty tracker.
func NewScanners(l Limits) *Scanners {
	return &Scanners{lim: l, seen: make(map[netip.Addr]*scanEntry), muted: make(map[netip.Addr]time.Time)}
}

func validateScanner(v *verrs, s *Settings, l Limits) {
	if s.ScannerMode != ScanOff && s.ScannerMode != ScanSuggest && s.ScannerMode != ScanBlock {
		v.add("scanner_mode", "choose off, suggest or block")
	}
	if s.ScannerMode == ScanBlock && !s.BansEnabled {
		v.add("scanner_mode", "blocking needs automatic bans turned on")
	}
	if len(s.ScannerPaths) > l.MaxScanPaths {
		v.add("scanner_paths", "at most %d entries", l.MaxScanPaths)
	}
	for i, p := range s.ScannerPaths {
		if len(p) < scanMinPath || len(p) > scanMaxPath || !strings.HasPrefix(p, "/") || !trafficpolicy.SafeHeaderValue(p) {
			v.add("scanner_paths["+strconv.Itoa(i)+"]", "must start with / and be %d to %d printable characters", scanMinPath, scanMaxPath)
		}
	}
}

func compileScannerPaths(custom []string) []string {
	if len(custom) == 0 {
		return DefaultScannerPaths()
	}
	out := make([]string, len(custom))
	for i, p := range custom {
		out[i] = strings.ToLower(p)
	}
	return out
}

// probeMatch returns the list entry path hits. A page that exists is no
// probe (a site owner signing in), except for dot files, which many single
// page apps answer with 200.
func probeMatch(patterns []string, path string, status int) (string, bool) {
	for _, p := range patterns {
		if (status >= 400 || strings.HasPrefix(p, "/.")) && containsFold(path, p) {
			return p, true
		}
	}
	return "", false
}

// scan judges one finished request and, in block mode only, bans a client
// that just became a suspect.
func (e *Engine) scan(req *Request, v Verdict, status int, now time.Time) {
	st := e.settings.Load()
	if st.ScannerMode == ScanOff || v.Action == ActionAllow || v.Reason == ReasonBan || v.Reason == ReasonAttack ||
		!req.IP.IsValid() || req.IP.IsLoopback() || protected(req.IP) {
		return
	}
	// Another site can make its visitors' browsers request probe paths here.
	if strings.EqualFold(req.Header.Get("Sec-Fetch-Site"), "cross-site") {
		return
	}
	probe, hit := probeMatch(*e.scanPaths.Load(), req.Path, status)
	if (!hit && status != 404) || e.Verified(req, now) {
		return
	}
	if e.Scanners.observe(req, probe, status, now) && st.ScannerMode == ScanBlock {
		e.Bans.Add(req.IP, BanReasonScanner, e.lim.BanDuration, now)
	}
}

// observe counts one probe (or a plain missing page when probe is empty) and
// reports whether it just made the client a suspect.
func (s *Scanners) observe(req *Request, probe string, status int, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if until, ok := s.muted[req.IP]; ok {
		if now.Before(until) {
			return false
		}
		delete(s.muted, req.IP)
	}
	e := s.seen[req.IP]
	if e == nil && len(s.seen) >= s.lim.ScanMaxClients {
		s.evict(now)
	}
	if e == nil || s.stale(e, now) {
		e = &scanEntry{start: now, s: Suspect{IP: req.IP, FirstSeen: now}}
		s.seen[req.IP] = e
	}
	e.s.LastSeen = now
	e.s.UserAgent = clip(req.UserAgent, scanMaxUA)
	addSample(&e.s.Hosts, req.Host, scanMaxHosts)
	addSample(&e.s.Paths, normalizePath(req.Path), scanMaxPaths)
	if probe != "" {
		e.s.Probes++
		addSample(&e.probed, probe, scanMaxProbes)
	}
	if status == 404 {
		e.s.NotFound++
	}
	if e.flagged {
		return false
	}
	switch {
	case len(e.probed) >= s.lim.ScanProbes:
		e.s.Kind = ScanKindProbe
	case e.s.NotFound >= s.lim.ScanNotFound:
		e.s.Kind = ScanKindNotFound
	default:
		return false
	}
	e.flagged = true
	return true
}

func addSample(list *[]string, v string, limit int) {
	if v != "" && len(*list) < limit && !slices.Contains(*list, v) {
		*list = append(*list, clip(v, 253))
	}
}

// evict makes room for one client: stale entries first, then an unflagged
// one, then the flagged one seen longest ago.
func (s *Scanners) evict(now time.Time) {
	var plain, oldest netip.Addr
	var oldestSeen time.Time
	for ip, e := range s.seen {
		switch {
		case s.stale(e, now):
			delete(s.seen, ip)
		case !e.flagged:
			plain = ip
		case oldestSeen.IsZero() || e.s.LastSeen.Before(oldestSeen):
			oldest, oldestSeen = ip, e.s.LastSeen
		}
	}
	if len(s.seen) < s.lim.ScanMaxClients {
		return
	}
	if plain.IsValid() {
		delete(s.seen, plain)
		return
	}
	delete(s.seen, oldest)
}

func (s *Scanners) stale(e *scanEntry, now time.Time) bool {
	if e.flagged {
		return now.Sub(e.s.LastSeen) >= scanKeep
	}
	return now.Sub(e.start) >= s.lim.ScanWindow
}

// List returns the flagged clients, most recently seen first.
func (s *Scanners) List(now time.Time) []Suspect {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Suspect{}
	for ip, e := range s.seen {
		if s.stale(e, now) {
			delete(s.seen, ip)
			continue
		}
		if e.flagged {
			c := e.s
			c.Paths, c.Hosts = slices.Clone(e.s.Paths), slices.Clone(e.s.Hosts)
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeen.After(out[j].LastSeen) })
	return out
}

// Dismiss forgets ip and ignores it for a day. It reports whether ip was listed.
func (s *Scanners) Dismiss(ip netip.Addr, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.seen[ip]
	if !ok || !e.flagged {
		return false
	}
	delete(s.seen, ip)
	for k, until := range s.muted {
		if !now.Before(until) || len(s.muted) >= s.lim.ScanMaxClients {
			delete(s.muted, k)
		}
	}
	s.muted[ip] = now.Add(scanKeep)
	return true
}
