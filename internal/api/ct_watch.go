package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/ctwatch"
	"github.com/glincker/levelrail/internal/netclient"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	ctWatchRuleID   = "ct_watch"
	ctWatchRuleName = "Unknown certificate in Certificate Transparency"
	ctWatchPoll     = time.Minute
)

// ctWatchState is the last result of the watch; it lives in memory because a restart only delays the next look.
type ctWatchState struct {
	mu        sync.Mutex
	running   bool
	lastRun   time.Time
	lastErr   string
	checked   int
	findings  []ctWatchFinding
	notified  map[string]bool
	firstSeen map[string]time.Time
	// offset rotates the start of the domain list so a cap still covers every name over runs.
	offset int
}

// ctHistoryReader reads past notifications so a restart does not repeat them.
type ctHistoryReader interface {
	ListHistory(ctx context.Context, f alerting.HistoryFilter) ([]alerting.HistoryEntry, error)
}

const ctNotifiedSeedLimit = 2000

type ctWatchFinding struct {
	ctwatch.Finding
	App string `json:"app,omitempty"`
}

type ctWatchStatus struct {
	Enabled   bool             `json:"enabled"`
	Interval  string           `json:"interval"`
	LastRun   *time.Time       `json:"last_run,omitempty"`
	LastError string           `json:"last_error,omitempty"`
	Checked   int              `json:"checked"`
	Findings  []ctWatchFinding `json:"findings"`
}

func (rt *Router) ctWatchSetting() (enabled bool, interval time.Duration) {
	// ref: 0f32c80592b3
	if rt.runtimeSettings == nil {
		return false, 6 * time.Hour
	}
	ctx := context.Background()
	return rt.runtimeSettings.Bool(ctx, runtimesettings.KeyCTWatchEnabled), rt.runtimeSettings.Duration(ctx, runtimesettings.KeyCTWatchInterval)
}

// ctManagedDomains lists public-looking managed names, capped by the run limit.
func (rt *Router) ctManagedDomains(ctx context.Context, limit int) (names []string, owners map[string][]string, err error) {
	owners, err = rt.domainOwners(ctx)
	if err != nil {
		return nil, nil, err
	}
	set := map[string]bool{}
	for d := range owners {
		set[d] = true
	}
	if h := strings.ToLower(rt.publicHost); h != "" {
		set[h] = true
	}
	for d := range set {
		if ctPublicName(d) {
			names = append(names, d)
		}
	}
	sort.Strings(names)
	if limit > 0 && len(names) > limit {
		st := &rt.ctWatch
		st.mu.Lock()
		start := st.offset % len(names)
		st.offset = (start + limit) % len(names)
		st.mu.Unlock()
		rotated := append(append([]string{}, names[start:]...), names[:start]...)
		names = rotated[:limit]
	}
	return names, owners, nil
}

func ctPublicName(d string) bool {
	if !strings.Contains(d, ".") || strings.Contains(d, "*") || net.ParseIP(d) != nil {
		return false
	}
	for _, s := range []string{".local", ".localhost", ".internal", ".test", ".lan", ".home.arpa", ".invalid", ".example"} {
		if strings.HasSuffix(d, s) {
			return false
		}
	}
	return true
}

// RunCTWatch checks on the configured interval until ctx ends; it does nothing while the setting is off.
func (rt *Router) RunCTWatch(ctx context.Context) error {
	t := time.NewTicker(ctWatchPoll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
		enabled, interval := rt.ctWatchSetting()
		rt.ctWatch.mu.Lock()
		due := time.Since(rt.ctWatch.lastRun) >= interval
		rt.ctWatch.mu.Unlock()
		if enabled && due {
			rt.runCTWatchOnce(ctx)
		}
	}
}

// runCTWatchOnce looks up each managed domain and records unknown certificates; a second concurrent call is skipped.
func (rt *Router) runCTWatchOnce(ctx context.Context) {
	st := &rt.ctWatch
	st.mu.Lock()
	if st.running {
		st.mu.Unlock()
		return
	}
	st.running = true
	st.mu.Unlock()

	findings, checked, err := rt.ctWatchLookup(ctx)

	// Channel sends happen after the state lock is released, so a slow channel never blocks a status read.
	for _, e := range rt.ctWatchRecordState(ctx, findings, checked, err) {
		rt.raisePlatformNotice(context.WithoutCancel(ctx), e)
	}
}

// ctWatchRecordState stores the run result and returns one notice per certificate not reported before.
func (rt *Router) ctWatchRecordState(ctx context.Context, findings []ctWatchFinding, checked int, err error) []alerting.HistoryEntry {
	st := &rt.ctWatch
	st.mu.Lock()
	defer st.mu.Unlock()
	st.running = false
	st.lastRun = time.Now()
	st.lastErr = ""
	if err != nil {
		st.lastErr = err.Error()
	}
	st.checked = checked
	st.findings = findings
	if st.notified == nil {
		seen := map[string]bool{}
		if hr, ok := rt.inbox.(ctHistoryReader); ok {
			rows, herr := hr.ListHistory(context.WithoutCancel(ctx), alerting.HistoryFilter{RuleID: ctWatchRuleID, Limit: ctNotifiedSeedLimit})
			if herr != nil {
				// Stay unseeded and send nothing, so the next run retries instead of repeating old notices.
				rt.logger.Warn("api: ct watch: read past notifications failed", slog.String("error", herr.Error()))
				return nil
			}
			for _, e := range rows {
				if k, ok := strings.CutPrefix(e.ResourceID, "ct:"); ok {
					seen[k] = true
				}
			}
		}
		st.notified = seen
	}
	_, canRecord := rt.inbox.(noticeHistoryWriter)
	var notices []alerting.HistoryEntry
	for _, f := range findings {
		key := f.Domain + "/" + f.Serial
		if st.notified[key] || !canRecord {
			continue
		}
		if len(st.notified) > 100*len(findings)+1000 {
			st.notified = map[string]bool{}
		}
		st.notified[key] = true
		notices = append(notices, alerting.HistoryEntry{
			RuleID: ctWatchRuleID, RuleName: ctWatchRuleName, RuleKind: ctWatchRuleID,
			ResourceID: "ct:" + key, App: f.App, Severity: alerting.SeverityWarning,
			Event:  alerting.EventFired,
			Detail: fmt.Sprintf("A certificate for %s (serial %s, issuer %s, valid from %s) is in public Certificate Transparency logs but was not issued by this server.", f.Domain, f.Serial, f.Issuer, f.NotBefore.Format("2006-01-02")),
		})
	}
	return notices
}

func (rt *Router) ctWatchLookup(ctx context.Context) ([]ctWatchFinding, int, error) {
	if rt.runtimeSettings == nil {
		return nil, 0, errors.New("runtime settings are not available")
	}
	rs := rt.runtimeSettings
	names, owners, err := rt.ctManagedDomains(ctx, rs.Int(ctx, runtimesettings.KeyCTWatchMaxDomains))
	if err != nil {
		return nil, 0, fmt.Errorf("list domains: %w", err)
	}
	now := time.Now()
	infos, err := alerting.ListCertificates(ctx, rt.certs, rt.certWarningWindow(), now, rt.logger)
	if err != nil {
		return nil, 0, fmt.Errorf("list certificates: %w", err)
	}
	known := map[string]bool{}
	for _, i := range infos {
		known[ctwatch.NormalizeSerial(i.Serial)] = true
	}
	fetcher := ctwatch.HTTPFetcher{
		Client: netclient.New(), Template: rs.String(ctx, runtimesettings.KeyCTWatchSourceURL),
		MaxBytes: int64(rs.Int(ctx, runtimesettings.KeyCTWatchMaxKB)) * 1024,
	}
	var out []ctWatchFinding
	var firstErr error
	for _, d := range names {
		fs, err := ctwatch.Check(ctx, fetcher, d, known, rt.ctSince(d, infos, now), now)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", d, err)
			}
			continue
		}
		app := ""
		if o := owners[d]; len(o) > 0 {
			app = o[0]
		}
		for _, f := range fs {
			out = append(out, ctWatchFinding{Finding: f, App: app})
		}
	}
	return out, len(names), firstErr
}

// ctSince is when the domain was added: its oldest local certificate, else the first time this watch saw it.
func (rt *Router) ctSince(domain string, infos []alerting.CertInfo, now time.Time) time.Time {
	var since time.Time
	for _, i := range infos {
		match := strings.EqualFold(i.Domain, domain)
		for _, s := range i.SANs {
			match = match || strings.EqualFold(s, domain)
		}
		if match && (since.IsZero() || i.NotBefore.Before(since)) {
			since = i.NotBefore
		}
	}
	st := &rt.ctWatch
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.firstSeen == nil {
		st.firstSeen = map[string]time.Time{}
	}
	// Keep the earliest start seen so a renewal never moves the window forward.
	t, ok := st.firstSeen[domain]
	switch {
	case !since.IsZero() && (!ok || since.Before(t)):
		st.firstSeen[domain] = since
		return since
	case ok:
		return t
	}
	st.firstSeen[domain] = now
	return now
}

func (rt *Router) ctWatchStatus(r *http.Request) (ctWatchStatus, error) {
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		return ctWatchStatus{}, fmt.Errorf("ct watch visibility: %w", err)
	}
	owners, err := rt.domainOwners(r.Context())
	if err != nil {
		return ctWatchStatus{}, fmt.Errorf("ct watch domains: %w", err)
	}
	enabled, interval := rt.ctWatchSetting()
	out := ctWatchStatus{Enabled: enabled, Interval: interval.String(), Findings: []ctWatchFinding{}}
	st := &rt.ctWatch
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.lastRun.IsZero() {
		t := st.lastRun.UTC()
		out.LastRun = &t
	}
	out.Checked = st.checked
	// The error text names domains, so only root sees it.
	if rt.callerIsRoot(r) {
		out.LastError = st.lastErr
	}
	for _, f := range st.findings {
		if certVisible(f.Domain, nil, owners, canSee) {
			out.Findings = append(out.Findings, f)
		}
	}
	return out, nil
}

// handleGetCTWatch reports the Certificate Transparency watch state and unknown certificates for the domains the caller can see.
func (rt *Router) handleGetCTWatch(w http.ResponseWriter, r *http.Request) {
	s, err := rt.ctWatchStatus(r)
	if err != nil {
		rt.internalError(w, "api: ct watch status failed", err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

// handleRunCTWatch runs the Certificate Transparency check now and returns the new state; it needs the watch enabled.
func (rt *Router) handleRunCTWatch(w http.ResponseWriter, r *http.Request) {
	if enabled, _ := rt.ctWatchSetting(); !enabled {
		writeError(w, http.StatusConflict, "certificate transparency watch is off; turn on ct_watch.enabled first")
		return
	}
	rt.runCTWatchOnce(r.Context())
	rt.handleGetCTWatch(w, r)
}
