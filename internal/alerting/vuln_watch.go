package alerting

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// KindVulnNewCritical fires while a running release has critical findings that its deploy-time scan did not have.
const KindVulnNewCritical Kind = "vuln_new_critical"

const maxVulnNoticeIDs = 3

// VulnHit is one app whose serving release gained critical findings since it was deployed.
type VulnHit struct {
	App string
	IDs []string
}

// VulnSource lists apps with new criticals; it reports nothing while rescanning is off.
type VulnSource interface {
	NewCriticals(ctx context.Context) ([]VulnHit, error)
}

// SetVulnWatch enables kind=vuln_new_critical rules.
func (e *Engine) SetVulnWatch(src VulnSource) { e.vulns = src }

// EvaluateVulnNewCritical fires while any app has new critical findings. A redeploy replaces the baseline, so the rule then resolves.
func EvaluateVulnNewCritical(ctx context.Context, src VulnSource, r Rule, now time.Time) (Rule, string, error) {
	next := r
	next.LastEvaluatedAt = &now
	hits, err := src.NewCriticals(ctx)
	if err != nil {
		return r, "", fmt.Errorf("alerting: evaluate rule %q: new criticals: %w", r.ID, err)
	}
	v := float64(len(hits))
	next.LastValue = &v
	next = advanceState(next, r, len(hits) > 0, r.ForDuration, now)
	if len(hits) == 0 {
		return next, "", nil
	}
	lines := make([]string, 0, maxAdvisoryNoticeLines+1)
	for i, h := range hits {
		if i == maxAdvisoryNoticeLines {
			lines = append(lines, fmt.Sprintf("and %d more apps", len(hits)-i))
			break
		}
		ids := make([]string, 0, maxVulnNoticeIDs)
		for j, id := range h.IDs {
			if j == maxVulnNoticeIDs {
				ids = append(ids, fmt.Sprintf("and %d more", len(h.IDs)-j))
				break
			}
			ids = append(ids, cleanAlertText(id))
		}
		lines = append(lines, fmt.Sprintf("%s: %s", cleanAlertText(h.App), strings.Join(ids, ", ")))
	}
	return next, "new critical vulnerabilities in running releases: " + strings.Join(lines, "; "), nil
}
