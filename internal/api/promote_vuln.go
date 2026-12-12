package api

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

// promoteVulnLookback bounds how many of the source's deploys are searched for the image's scan.
const promoteVulnLookback = 20

// promoteVuln is what the known scan says about an image about to be promoted.
type promoteVuln struct {
	Scanner   string             `json:"scanner,omitempty"`
	Counts    supplychain.Counts `json:"counts"`
	Fixable   int                `json:"fixable"`
	Threshold string             `json:"threshold"`
	Blocked   bool               `json:"blocked"`
	Reason    string             `json:"reason,omitempty"`
}

// promoteVulnAtOrAbove counts findings at or above threshold; unknown severity only counts for "low".
func promoteVulnAtOrAbove(c supplychain.Counts, threshold string) int {
	// ref: 72764f3851b4
	n := c.Critical
	switch threshold {
	case "low":
		n += c.High + c.Medium + c.Low + c.Unknown
	case "medium":
		n += c.High + c.Medium
	case "high":
		n += c.High
	}
	return n
}

// promoteVulnReport finds the newest finished scan of image on source's deploys.
// It returns nil when scanning is off or the image was never scanned.
func (rt *Router) promoteVulnReport(ctx context.Context, source, image string, protected bool) *promoteVuln {
	if rt.supplyChain == nil || rt.deployAttempts == nil || image == "" {
		return nil
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, source)
	if err != nil {
		return nil
	}
	var ids []string
	for _, a := range attempts {
		if a.Image == image && a.Status == store.DeployAttemptStatusSucceeded {
			ids = append(ids, a.ID)
			if len(ids) == promoteVulnLookback {
				break
			}
		}
	}
	recs := rt.supplyChainRecords(ctx, ids)
	for _, id := range ids {
		rec, ok := recs[id]
		if !ok || rec.ScanStatus != supplychain.ScanOK || rec.Scan == nil {
			continue
		}
		return rt.evaluatePromoteVuln(ctx, rec.Scan, protected)
	}
	return nil
}

func (rt *Router) evaluatePromoteVuln(ctx context.Context, scan *supplychain.ScanSummary, protected bool) *promoteVuln {
	threshold := "off"
	if rt.runtimeSettings != nil {
		threshold = rt.runtimeSettings.String(ctx, runtimesettings.KeyPromoteVulnGate)
	}
	out := &promoteVuln{Scanner: scan.Scanner, Counts: scan.Counts, Fixable: scan.Fixable, Threshold: threshold}
	if threshold == "off" || !protected {
		return out
	}
	if n := promoteVulnAtOrAbove(scan.Counts, threshold); n > 0 {
		out.Blocked = true
		out.Reason = fmt.Sprintf("image has %d findings at or above %s (%d critical, %d high), the vulnerability gate for protected environments", n, threshold, scan.Counts.Critical, scan.Counts.High)
	}
	return out
}

// promoteVulnBlockers is the gate as a blocker list, so force overrides it like the other blockers.
func (rt *Router) promoteVulnBlockers(ctx context.Context, source, image string, protected bool) []string {
	if v := rt.promoteVulnReport(ctx, source, image, protected); v != nil && v.Blocked {
		return []string{v.Reason}
	}
	return nil
}
