package compose

import (
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	probepkg "github.com/glincker/levelrail/kit/probe"
)

// curlOKStatus is the status set `curl -f` accepts, see httpProbeFromCommand.
const curlOKStatus = "200-399"

// exportHealth writes the readiness check (or liveness, when that is all the
// app has) in the form resolveServiceHealth reads back.
func exportHealth(body map[string]any, d store.DesiredService) {
	if d.Health == nil {
		return
	}
	p := d.Health.Readiness
	if p == nil {
		p = d.Health.Liveness
	}
	if p == nil {
		return
	}
	start := exportStartPeriod(d.Health, *p)
	if p.Kind() != store.ProbeKindExec && d.Port <= 0 {
		return
	}
	if p.Platform || p.TCP || (p.Kind() == store.ProbeKindHTTP && needsPlatformProbe(*p)) {
		body["x-levelrail-healthcheck"] = exportPlatformProbe(*p, start)
		return
	}
	hc := map[string]any{"test": append([]string{"CMD"}, escapeEntries(exportProbeCommand(*p, d.Port))...)}
	for k, v := range map[string]time.Duration{"interval": p.Interval, "timeout": p.Timeout, "start_period": start} {
		if v > 0 {
			hc[k] = v.String()
		}
	}
	if p.Failures > 0 {
		hc["retries"] = p.Failures
	}
	body["healthcheck"] = hc
}

// needsPlatformProbe is true for a status set no curl or wget flag expresses.
// HTTPS stays on curl: the platform probe form has no scheme.
func needsPlatformProbe(p store.ServiceProbe) bool {
	return p.ExpectedStatus != "" && p.ExpectedStatus != curlOKStatus && p.Scheme != probepkg.SchemeHTTPS
}

func exportProbeCommand(p store.ServiceProbe, port int) []string {
	if len(p.Exec) > 0 {
		return p.Exec
	}
	scheme := "http"
	if p.Scheme == probepkg.SchemeHTTPS {
		scheme = probepkg.SchemeHTTPS
	}
	path, _, _ := strings.Cut(p.Path, "?")
	url := scheme + "://" + net.JoinHostPort("localhost", strconv.Itoa(port)) + path
	names := slices.Sorted(maps.Keys(p.Headers))
	if p.FollowRedirects == nil && p.ExpectedStatus == "" {
		cmd := []string{"wget", "-q", "-O", "/dev/null"}
		if p.TLSSkipVerify {
			cmd = append(cmd, "--no-check-certificate")
		}
		cmd = append(cmd, url)
		for _, n := range names {
			cmd = append(cmd, "--header", n+": "+p.Headers[n])
		}
		return cmd
	}
	cmd := []string{"curl", "-sS"}
	if p.ExpectedStatus != "" {
		cmd = append(cmd, "--fail")
	}
	if p.FollowRedirects == nil || *p.FollowRedirects {
		cmd = append(cmd, "--location")
	}
	if p.TLSSkipVerify {
		cmd = append(cmd, "--insecure")
	}
	// The URL comes first: the importer takes the first one, and a header value may hold another.
	cmd = append(cmd, url)
	for _, n := range names {
		cmd = append(cmd, "-H", n+": "+p.Headers[n])
	}
	return cmd
}

func exportPlatformProbe(p store.ServiceProbe, start time.Duration) spec.PlatformProbe {
	out := spec.PlatformProbe{
		Kind: spec.PlatformProbeTCP, Retries: p.Failures,
		Interval: durationToSpecString(p.Interval), Timeout: durationToSpecString(p.Timeout), StartPeriod: durationToSpecString(start),
	}
	if !p.TCP {
		out.Kind, out.ExpectStatus = spec.PlatformProbeHTTP, spec.StatusCodes(p.ExpectedStatus)
		out.Path, _, _ = strings.Cut(p.Path, "?")
		out.Headers = p.Headers
	}
	return out
}

// exportStartPeriod reverses startupFailures, or the ready budget when the app has no startup probe.
func exportStartPeriod(h *store.ServiceHealth, p store.ServiceProbe) time.Duration {
	retries := composeRetries(p.Failures)
	if s := h.Startup; s != nil && s.Interval > 0 && s.Failures > retries {
		return s.Interval * time.Duration(s.Failures-retries)
	}
	interval := p.Interval
	if interval <= 0 && p.Platform {
		interval = composeDefaultInterval
	}
	return max(h.ReadyTimeout-interval*time.Duration(retries), 0)
}

// exportLimits writes the hard caps and /dev/shm size this package reads back.
func exportLimits(body map[string]any, r *store.ServiceResources) {
	if r == nil {
		return
	}
	if r.MemoryBytes > 0 {
		body["mem_limit"] = strconv.FormatInt(r.MemoryBytes, 10)
	}
	if r.NanoCPUs > 0 {
		body["cpus"] = strconv.FormatFloat(float64(r.NanoCPUs)/1e9, 'f', -1, 64)
	}
	if r.ShmSizeBytes > 0 {
		body["shm_size"] = strconv.FormatInt(r.ShmSizeBytes, 10)
	}
}
