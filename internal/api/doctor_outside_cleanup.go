package api

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/hostdiag"
	"github.com/glincker/levelrail/internal/store"
)

// doctorCheckOutsideCleanup reports images lost to cleanups run outside the control plane and
// scheduled prune commands on the host. Every reader sees counts only; paths need a platform admin.
func (rt *Router) doctorCheckOutsideCleanup(ctx context.Context) doctorCheckResource {
	// ref: d8e3bf0fd0da
	res := doctorCheckResource{Code: "outside_cleanup", Name: "Outside cleanup"}
	if rt.imageGuard == nil {
		res.Status, res.Message = doctorStatusUnknown, "image integrity is not configured on this control plane"
		return res
	}
	rows, err := rt.imageGuard.Store.ListImageIntegrity(ctx)
	if err != nil {
		res.Status, res.Message = doctorStatusUnknown, "the image integrity result could not be read"
		return res
	}
	missing := 0
	for _, r := range rows {
		if r.State == store.ImageStateMissing {
			missing++
		}
	}
	scan := rt.hostPruneScan(ctx)
	schedules := "host schedules were not checked: " + scan.Reason
	switch scan.Status {
	case hostdiag.PruneScanClean:
		schedules = "no scheduled prune command found"
	case hostdiag.PruneScanFound:
		schedules = fmt.Sprintf("%d scheduled prune command(s) found on the host", len(scan.Findings))
	}
	res.Message = fmt.Sprintf("%d tracked image(s) missing; %s", missing, schedules)
	switch {
	case missing > 0 || scan.Status == hostdiag.PruneScanFound:
		res.Status = doctorStatusWarn
		res.Fix = "run images integrity as a platform admin for the files and apps, rebuild lost targets from their commit, and remove or narrow the scheduled command yourself: the janitor and images gc free space and keep rollback images"
		res.DocsPath = "/troubleshooting#rollback-images-removed"
	case scan.Enabled && scan.Status == hostdiag.PruneScanUnknown:
		res.Status = doctorStatusUnknown
	default:
		res.Status = doctorStatusOK
	}
	return res
}
