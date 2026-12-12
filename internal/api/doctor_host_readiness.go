package api

import (
	"context"
	"net/http"
	"runtime"
	"time"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/hostdiag"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Seams tests replace; production reads the real host.
var (
	hostReadinessReader hostdiag.Reader = hostdiag.OSReader{}
	hostReadinessGOOS                   = runtime.GOOS
)

func (rt *Router) hostReadinessThresholds(ctx context.Context) hostdiag.Thresholds {
	// ref: fcef533fb89a
	svc := rt.runtimeSettings
	if svc == nil {
		svc = runtimesettings.New(nil, func(string) (string, bool) { return "", false })
	}
	return hostdiag.Thresholds{
		MapCount:         int64(svc.Int(ctx, runtimesettings.KeyDoctorHostMinMapCount)),
		InotifyWatches:   int64(svc.Int(ctx, runtimesettings.KeyDoctorHostMinInotifyWatches)),
		InotifyInstances: int64(svc.Int(ctx, runtimesettings.KeyDoctorHostMinInotifyInstance)),
		EOLWarnDays:      svc.Int(ctx, runtimesettings.KeyDoctorHostEOLWarnDays),
	}
}

// hostReadinessReport is the body of GET /api/v1/doctor/host-readiness.
type hostReadinessReport struct {
	Platform string            `json:"platform"`
	Results  []hostdiag.Result `json:"results"`
}

// handleDoctorHostReadiness reports host kernel settings, clock sync and OS support date, read only, root only.
func (rt *Router) handleDoctorHostReadiness(w http.ResponseWriter, r *http.Request) {
	res := hostdiag.Evaluate(hostReadinessReader, hostReadinessGOOS, time.Now(), rt.hostReadinessThresholds(r.Context()))
	writeJSON(w, http.StatusOK, hostReadinessReport{Platform: hostReadinessGOOS, Results: res})
}

// doctorCheckHostReadiness surfaces the readiness results in the doctor list. Not applicable
// results are dropped so macOS and Windows hosts see no noise.
func (rt *Router) doctorCheckHostReadiness(ctx context.Context) []doctorCheckResource {
	var out []doctorCheckResource
	for _, h := range hostdiag.Evaluate(hostReadinessReader, hostReadinessGOOS, time.Now(), rt.hostReadinessThresholds(ctx)) {
		if h.Status == hostdiag.StatusNA {
			continue
		}
		c := doctorCheckResource{Code: "host_readiness:" + h.Check, Name: h.Check, Message: hostReadinessSummary(h), Fix: h.Fix}
		switch h.Status {
		case hostdiag.StatusOK:
			c.Status = doctorStatusOK
		case hostdiag.StatusWarn:
			c.Status = doctorStatusWarn
		default:
			c.Status = doctorStatusUnknown
		}
		out = append(out, c)
	}
	return out
}

// hostReadinessSummary is the one line table text: state, value and wanted, short enough for
// 80 columns. The full sentence stays in the host-readiness route.
func hostReadinessSummary(h hostdiag.Result) string {
	if h.Value == "" || h.Want == "" {
		if hostdiag.ValidRequirementCheck(h.Check) {
			return "could not be read"
		}
		return h.Message
	}
	if !hostdiag.ValidRequirementCheck(h.Check) {
		return h.Value + ", date " + h.Want
	}
	if h.Status == hostdiag.StatusOK {
		return h.Value + " (needs " + h.Want + ")"
	}
	return h.Value + ", needs " + h.Want
}

// hostRequirementWarnings lists unmet host_requirements of a template on the control plane host.
// It warns and never blocks an install.
func hostRequirementWarnings(tpl catalog.Template) []string {
	if tpl.Manifest == nil {
		return nil
	}
	var out []string
	for _, h := range tpl.Manifest.HostRequirements {
		res := hostdiag.CheckSysctl(hostReadinessReader, hostReadinessGOOS, h.Check, h.Min)
		if res.Status == hostdiag.StatusWarn {
			out = append(out, res.Message+".\n"+res.Fix)
		}
	}
	return out
}
