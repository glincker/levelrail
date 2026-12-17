package alerting

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// CertServedFinding is one routed host whose served certificate is not what it should be.
type CertServedFinding struct {
	Host   string
	Status string
	Detail string
}

// CertServedSource returns the newest served-certificate check. checked is false until a cycle finishes.
type CertServedSource interface {
	CertServedMismatches(ctx context.Context) (findings []CertServedFinding, checked bool, err error)
}

// CertServedHealth holds the last cycle's findings in memory.
type CertServedHealth struct {
	mu       sync.Mutex
	checked  bool
	findings []CertServedFinding
}

var defaultCertServedHealth = &CertServedHealth{}

// DefaultCertServedHealth is the process-wide holder the checker writes and the engine reads.
func DefaultCertServedHealth() *CertServedHealth { return defaultCertServedHealth }

// Set replaces the findings with those of a finished cycle.
func (h *CertServedHealth) Set(findings []CertServedFinding) {
	// ref: 025e9436e8ea
	h.mu.Lock()
	defer h.mu.Unlock()
	h.checked, h.findings = true, slices.Clone(findings)
}

// CertServedMismatches implements CertServedSource.
func (h *CertServedHealth) CertServedMismatches(context.Context) ([]CertServedFinding, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.findings), h.checked, nil
}

// EvaluateCertServed runs one KindCertServedMismatch rule and returns the failing hosts for per-host dedup.
// Before the first cycle the rule is left as is, so a restart does not resolve a firing alert.
func EvaluateCertServed(ctx context.Context, source CertServedSource, r Rule, now time.Time) (Rule, string, []string, error) {
	findings, checked, err := source.CertServedMismatches(ctx)
	if err != nil {
		return r, "", nil, fmt.Errorf("alerting: evaluate rule %q: read served certificate check: %w", r.ID, err)
	}
	next := r
	next.LastEvaluatedAt = &now
	if !checked {
		return next, "", nil, nil
	}
	hosts := make([]string, 0, len(findings))
	lines := make([]string, 0, len(findings))
	for _, f := range findings {
		hosts = append(hosts, f.Host)
		lines = append(lines, fmt.Sprintf("%s: %s (%s)", f.Host, f.Detail, strings.ReplaceAll(f.Status, "_", " ")))
	}
	slices.Sort(lines)
	v := float64(len(findings))
	next.LastValue = &v
	var notice string
	if len(findings) > 0 {
		notice = "Hosts serving an unexpected certificate: " + strings.Join(lines, "; ")
	}
	return advanceState(next, r, len(findings) > 0, 0, now), notice, hosts, nil
}
