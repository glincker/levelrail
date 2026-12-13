package api

import (
	"context"
	"fmt"
	"net/url"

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
	// Held is set instead of Blocked when the gate action is hold: the promote goes to the approvers.
	Held   bool   `json:"held,omitempty"`
	Reason string `json:"reason,omitempty"`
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
	ids := rt.promoteImageAttemptIDs(ctx, source, image)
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

// promoteImageAttemptIDs lists the newest succeeded deploys of source that ran image.
func (rt *Router) promoteImageAttemptIDs(ctx context.Context, source, image string) []string {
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
	return ids
}

// promoteSBOMURL links the newest stored SBOM of the image being promoted, or "" when there is none.
func (rt *Router) promoteSBOMURL(ctx context.Context, source, image string) string {
	if rt.supplyChain == nil || rt.deployAttempts == nil || image == "" {
		return ""
	}
	ids := rt.promoteImageAttemptIDs(ctx, source, image)
	recs := rt.supplyChainRecords(ctx, ids)
	for _, id := range ids {
		if rec, ok := recs[id]; ok && rec.SBOMBytes > 0 {
			return "/api/v1/apps/" + url.PathEscape(source) + "/deployments/" + url.PathEscape(id) + "/sbom?download=true"
		}
	}
	return ""
}

// approvalVulnReport is the gate's view of a pending promote approval, only when the gate holds it.
func (rt *Router) approvalVulnReport(ctx context.Context, a store.DeployApproval) *promoteVuln {
	if a.Action != store.DeployApprovalActionPromote || a.Status != store.DeployApprovalStatusPending || a.SourceServiceName == "" {
		return nil
	}
	if v := rt.promoteVulnReport(ctx, a.SourceServiceName, a.Image, true); v != nil && v.Held {
		return v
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
		if rt.runtimeSettings != nil && rt.runtimeSettings.String(ctx, runtimesettings.KeyPromoteVulnGateAction) == "hold" {
			out.Held = true
		} else {
			out.Blocked = true
		}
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
