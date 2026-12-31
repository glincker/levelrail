package monitor

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/glincker/levelrail/kit/netguard"
)

// StateUnknown is reported when too few locations answered to judge the target.
const StateUnknown = "unknown"

// Per location outcomes. Only ok and fail are answers that count toward the quorum.
const (
	LocationOK          = "ok"
	LocationFail        = "fail"
	LocationUnsupported = "unsupported"
	LocationUnreachable = "unreachable"
	LocationRefused     = "refused"
)

// Errors a RemoteProber returns for a location that gave no answer.
var (
	ErrLocationUnsupported = errors.New("monitor: node agent does not support monitor probes")
	ErrLocationUnreachable = errors.New("monitor: node did not answer")
)

// RemoteSlack is the transport time allowed on top of a monitor's own timeout.
const RemoteSlack = 5 * time.Second

// DefaultUnknownAlertRounds applies when no unknown alert source is set.
const DefaultUnknownAlertRounds = 5

// RemoteProber runs one http or tcp check from a node.
type RemoteProber interface {
	ProbeFrom(ctx context.Context, nodeID string, m Monitor) (Result, error)
}

// LocationResult is one location's outcome in one probe round.
type LocationResult struct {
	MonitorID string
	At        int64
	Location  string
	Status    string
	LatencyMS int
	Code      int
	Reason    string
}

// LocationStore keeps per location history. A Store that implements it gets the rows.
type LocationStore interface {
	InsertLocationResults(ctx context.Context, rows []LocationResult) error
	ListLocationResults(ctx context.Context, id string, since int64, limit int) ([]LocationResult, error)
	PruneLocationResults(ctx context.Context, id string, before int64, limit int) (int, error)
}

// Locations is where m is probed from. Kinds and header monitors that cannot leave the control plane stay on it.
func (m Monitor) Locations() []string {
	// ref: c734e2973ac7
	if len(m.Spec.Locations) == 0 || !remoteCapable(m) {
		return []string{Location}
	}
	return m.Spec.Locations
}

func remoteCapable(m Monitor) bool {
	// A node is sent only the target, so reply checks would be silently skipped there.
	return (m.Kind == KindHTTP || m.Kind == KindTCP) && len(m.Spec.HeaderNames) == 0 &&
		len(m.Spec.JSON) == 0 && len(m.Spec.ResponseHeaders) == 0
}

func usesNodes(locations []string) bool {
	return slices.ContainsFunc(locations, func(l string) bool { return l != Location })
}

func validateLocations(m Monitor, cfg Config, bad func(string, ...any) error) error {
	if len(m.Spec.Locations) == 0 {
		return nil
	}
	limit := cfg.MaxLocations
	if limit <= 0 {
		limit = DefaultMaxLocations
	}
	if len(m.Spec.Locations) > limit {
		return bad("at most %d locations (APP_MONITOR_MAX_LOCATIONS)", limit)
	}
	seen := map[string]bool{}
	for _, l := range m.Spec.Locations {
		if !nodeIDRe.MatchString(l) || seen[l] {
			return bad("locations must be distinct, each %q or a node id", Location)
		}
		seen[l] = true
	}
	if usesNodes(m.Spec.Locations) {
		if m.Kind != KindHTTP && m.Kind != KindTCP {
			return bad("only http and tcp monitors can run from a node")
		}
		if len(m.Spec.HeaderNames) > 0 {
			return bad("header values stay on the control plane, so a monitor with headers cannot run from a node")
		}
		if len(m.Spec.JSON) > 0 || len(m.Spec.ResponseHeaders) > 0 {
			return bad("json field and response header checks run only on the control plane")
		}
	}
	return nil
}

// ValidateProbeSpec checks the target part of an http or tcp check received by a node.
func ValidateProbeSpec(m Monitor, cfg Config) error {
	bad := func(format string, args ...any) error {
		return errInvalidf(format, args...)
	}
	switch m.Kind {
	case KindTCP:
		return validateTCP(m.Spec, bad)
	case KindHTTP:
		return validateHTTP(m.Spec, cfg, bad)
	}
	return bad("only http and tcp checks run on a node")
}

// NewNodeChecker is NewChecker for a node. Even with the private network opt-in set on the node,
// loopback, link local and metadata addresses stay refused.
func NewNodeChecker(cfg Config) *Checker {
	c := NewChecker(cfg)
	if !netguard.AllowPrivate() {
		return c
	}
	transport := netguard.NewClientPrivateNetworks().Transport
	c.follow.Transport, c.noFollow.Transport = transport, transport
	c.strictPing = true
	c.dialer.Control = func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !netguard.IsPrivateNetworkAllowed(ap.Addr()) {
			return netguard.ErrBlockedAddress
		}
		return nil
	}
	return c
}

// Quorum judges one round. It is unknown unless more than half of the chosen locations answered,
// and down only when more than half of those answers failed.
func Quorum(rows []LocationResult) string { return judge(rows, len(rows)) }

// judge is Quorum over chosen locations; a fallback row adds an answer without widening the denominator.
func judge(rows []LocationResult, chosen int) string {
	answered, failed := 0, 0
	for _, r := range rows {
		switch r.Status {
		case LocationOK:
			answered++
		case LocationFail:
			answered++
			failed++
		}
	}
	switch {
	case answered*2 <= chosen:
		return StateUnknown
	case failed*2 > answered:
		return StateDown
	}
	return StateUp
}

// verdictResult folds the answers on the winning side into the monitor's single result.
func verdictResult(m Monitor, at int64, state string, rows []LocationResult) Result {
	out := Result{MonitorID: m.ID, At: at, OK: state == StateUp}
	want := LocationOK
	if state == StateDown {
		want = LocationFail
	}
	n, sum := 0, 0
	for _, r := range rows {
		if r.Status != want {
			continue
		}
		if n == 0 {
			out.Code, out.Reason = r.Code, r.Reason
		}
		n++
		sum += r.LatencyMS
	}
	if n > 0 {
		out.LatencyMS = sum / n
	}
	return out
}

func answerStatus(r Result) string {
	if r.OK {
		return LocationOK
	}
	return LocationFail
}

func (s *Service) probeLocation(ctx context.Context, m Monitor, location string, headers map[string]string) LocationResult {
	out := LocationResult{MonitorID: m.ID, Location: location}
	var r Result
	if location == Location {
		r = s.checker.Check(ctx, m, headers)
		out.Status = answerStatus(r)
	} else {
		if s.remote == nil {
			out.Status = LocationUnreachable
			return out
		}
		rctx, cancel := context.WithTimeout(ctx, m.Timeout+RemoteSlack)
		defer cancel()
		var err error
		r, err = s.remote.ProbeFrom(rctx, location, m)
		switch {
		case errors.Is(err, ErrLocationUnsupported):
			out.Status = LocationUnsupported
			return out
		case err != nil:
			out.Status = LocationUnreachable
			return out
		case !r.OK && (r.Reason == ReasonBlocked || r.Reason == ReasonBadRequest):
			// A node refusing the target says nothing about whether the target is up.
			out.Status = LocationRefused
		default:
			out.Status = answerStatus(r)
		}
	}
	out.LatencyMS, out.Code, out.Reason = r.LatencyMS, r.Code, shortReason(r.Reason)
	return out
}

// shortReason bounds text reported by a node.
func shortReason(s string) string {
	const limit = 64
	if len(s) > limit {
		s = s[:limit]
	}
	return strings.ToValidUTF8(s, "")
}

// probeLocations runs one round across m's locations and records the quorum verdict.
func (s *Service) probeLocations(ctx context.Context, m Monitor, locations []string, headers map[string]string) {
	rows := make([]LocationResult, len(locations))
	var wg sync.WaitGroup
	for i, l := range locations {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rows[i] = s.probeLocation(ctx, m, l, headers)
		}()
	}
	wg.Wait()
	// Missing node answers must not hide an outage, so the control plane votes in their place.
	if Quorum(rows) == StateUnknown && !slices.Contains(locations, Location) {
		fallback := s.probeLocation(ctx, m, Location, headers)
		if fallback.Reason == ReasonBlocked || fallback.Reason == ReasonBadRequest {
			fallback.Status = LocationRefused
		}
		rows = append(rows, fallback)
	}
	if ctx.Err() != nil {
		return
	}
	at := s.now().Unix()
	for i := range rows {
		rows[i].At = at
	}
	if ls, ok := s.store.(LocationStore); ok {
		if err := ls.InsertLocationResults(ctx, rows); err != nil {
			s.logger.Warn("monitors: store location results failed", slog.String("monitor", m.ID), slog.String("error", err.Error()))
		}
	}
	state := judge(rows, len(locations))
	s.trackUnknown(m, state == StateUnknown)
	// No verdict means no sample, so uptime and the confirmed state both hold.
	if state == StateUnknown {
		return
	}
	r := verdictResult(m, at, state, rows)
	s.batcher.Add(r)
	s.tracker.Observe(m, r)
}

// canonicalLocations folds the control plane's own node into "cp", which has no agent to ask.
func (s *Service) canonicalLocations(locations []string) []string {
	if s.localNode == "" || !slices.Contains(locations, s.localNode) {
		return locations
	}
	out := make([]string, 0, len(locations))
	for _, l := range locations {
		if l == s.localNode {
			l = Location
		}
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

type unknownRun struct {
	rounds   int
	notified bool
}

// SetUnknownRoundsSource makes the unknown alert threshold follow fn on each round; 0 turns it off. Call before Run.
func (s *Service) SetUnknownRoundsSource(fn func() int) { s.unknownRoundsFn = fn }

// trackUnknown counts consecutive unknown rounds and notifies once per run, then once when it ends.
func (s *Service) trackUnknown(m Monitor, unknown bool) {
	threshold := DefaultUnknownAlertRounds
	if s.unknownRoundsFn != nil {
		threshold = s.unknownRoundsFn()
	}
	s.unknownMu.Lock()
	run := s.unknown[m.ID]
	var fire bool
	if unknown {
		if s.unknown == nil {
			s.unknown = map[string]unknownRun{}
		}
		run.rounds++
		fire = !run.notified && threshold > 0 && run.rounds >= threshold
		run.notified = run.notified || fire
		s.unknown[m.ID] = run
	} else {
		fire = run.notified
		delete(s.unknown, m.ID)
	}
	s.unknownMu.Unlock()
	if fire && s.onUnknown != nil {
		s.onUnknown(m, run.rounds, unknown)
	}
}

func (s *Service) forgetUnknown(id string) {
	s.unknownMu.Lock()
	defer s.unknownMu.Unlock()
	delete(s.unknown, id)
}

// isUnknown reports an unjudged monitor. A confirmed outage is never downgraded to unknown.
func (s *Service) isUnknown(id string) bool {
	s.unknownMu.Lock()
	_, ok := s.unknown[id]
	s.unknownMu.Unlock()
	if !ok {
		return false
	}
	st := s.tracker.State(id)
	return st != StateDown && st != StateRecovering
}
