package compose

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	probepkg "github.com/glincker/levelrail/kit/probe"
)

// healthcheckURLPattern locates an http(s):// URL embedded in a
// CMD/CMD-SHELL healthcheck command string, the shape a curl or wget
// based check declares its target in.
var healthcheckURLPattern = regexp.MustCompile(`https?://[^\s"']+`)

// composeHealth is a compose healthcheck: block resolved into this
// platform's readiness probe shape.
type composeHealth struct {
	store.ServiceProbe
	ReadyTimeout time.Duration
	// StartPeriod is compose's grace window. fromHealthcheck marks a probe
	// that came from a healthcheck: block, which also drives liveness.
	StartPeriod     time.Duration
	fromHealthcheck bool
}

// composeDefaultInterval is Docker's documented healthcheck interval, used
// to size the startup budget when the file leaves interval unset.
const composeDefaultInterval = 30 * time.Second

// composeDefaultRetries is Docker's documented healthcheck retries.
const composeDefaultRetries = 3

func composeRetries(n int) int {
	if n <= 0 {
		return composeDefaultRetries
	}
	return n
}

// composeReadyTimeout is Docker's own budget: failures inside start_period
// don't count, then retries failures at interval mark it unhealthy. Unset
// values take Docker's defaults so a short start_period never cuts the budget.
func composeReadyTimeout(startPeriod, interval time.Duration, retries int) time.Duration {
	if interval <= 0 {
		interval = composeDefaultInterval
	}
	return startPeriod + interval*time.Duration(composeRetries(retries))
}

// tcpOnlyPattern matches the bash-only "< /dev/tcp/host/port" connect
// check: it proves nothing an HTTP or exec probe could not, and fails
// outright under the busybox/dash shells most images ship.
var tcpOnlyPattern = regexp.MustCompile(`/dev/tcp/`)

// resolveHealthcheck interprets serviceKey's healthcheck: block. A nil hc,
// an empty test, or "NONE" mean no check: (nil, "", nil). A curl/wget
// command becomes an HTTP(S) probe honoring its redirect, TLS and -f
// flags; any other command becomes an exec probe run inside the
// container, except a bare /dev/tcp connect check, which is left unset
// with a warning. err is only for a structurally broken block.
func resolveHealthcheck(serviceKey string, hc *Healthcheck) (*composeHealth, string, error) {
	if hc == nil || len(hc.Test) == 0 || hc.Disable {
		return nil, "", nil
	}

	command, argv, disabled, err := healthcheckCommand(serviceKey, hc.Test)
	if err != nil {
		return nil, "", err
	}
	if disabled {
		return nil, "", nil
	}

	probe, ok := httpProbeFromCommand(command)
	if ok {
		probe.Headers = headersFromArgv(argv)
	} else {
		if tcpOnlyPattern.MatchString(command) {
			warning := fmt.Sprintf("service %q: healthcheck command %q is a bare TCP connect check, which has no readiness equivalent here; deploy it with an app.yaml health: block (HTTP path or exec) if one is needed", serviceKey, command)
			return nil, warning, nil
		}
		probe = store.ServiceProbe{Exec: argv}
	}

	interval, err := parseComposeDuration(hc.Interval)
	if err != nil {
		return nil, "", fmt.Errorf("service %q: healthcheck.interval: %w", serviceKey, err)
	}
	timeout, err := parseComposeDuration(hc.Timeout)
	if err != nil {
		return nil, "", fmt.Errorf("service %q: healthcheck.timeout: %w", serviceKey, err)
	}
	startPeriod, err := parseComposeDuration(hc.StartPeriod)
	if err != nil {
		return nil, "", fmt.Errorf("service %q: healthcheck.start_period: %w", serviceKey, err)
	}
	probe.Interval, probe.Timeout, probe.Failures = interval, timeout, hc.Retries

	out := &composeHealth{ServiceProbe: probe, StartPeriod: startPeriod, fromHealthcheck: true}
	if startPeriod > 0 {
		out.ReadyTimeout = composeReadyTimeout(startPeriod, interval, hc.Retries)
	}
	return out, "", nil
}

// devTCPTargetPattern captures the port of a loopback /dev/tcp connect.
var devTCPTargetPattern = regexp.MustCompile(`/dev/tcp/(?:127\.0\.0\.1|localhost|0\.0\.0\.0)/(\d+)`)

// tcpHealthFromDroppedCheck turns a /dev/tcp check that declared a
// start_period into a TCP readiness probe on the published port, so the
// slow-boot grace is not lost with the check. nil when there is no
// start_period or no published port to connect to.
func tcpHealthFromDroppedCheck(hc *Healthcheck, mainPort int) *composeHealth {
	if hc == nil || mainPort == 0 {
		return nil
	}
	command, _, _, err := healthcheckCommand("", hc.Test)
	if err != nil {
		return nil
	}
	m := devTCPTargetPattern.FindStringSubmatch(command)
	if m == nil || m[1] != strconv.Itoa(mainPort) {
		return nil
	}
	startPeriod, err := parseComposeDuration(hc.StartPeriod)
	if err != nil || startPeriod <= 0 {
		return nil
	}
	interval, err := parseComposeDuration(hc.Interval)
	if err != nil {
		return nil
	}
	timeout, err := parseComposeDuration(hc.Timeout)
	if err != nil {
		return nil
	}
	if interval <= 0 {
		interval = composeDefaultInterval
	}
	probe := store.ServiceProbe{TCP: true, Interval: interval, Timeout: timeout, Failures: hc.Retries}
	return &composeHealth{
		ServiceProbe:    probe,
		StartPeriod:     startPeriod,
		ReadyTimeout:    composeReadyTimeout(startPeriod, interval, hc.Retries),
		fromHealthcheck: true,
	}
}

// healthcheckCommand normalizes test into a shell command string (for
// matching) and the argv an exec probe would run. CMD keeps its argv;
// CMD-SHELL, and a list with no recognized prefix (Compose's own
// leniency), run through /bin/sh -c.
func healthcheckCommand(serviceKey string, test []string) (command string, argv []string, disabled bool, err error) {
	switch test[0] {
	case "NONE":
		return "", nil, true, nil
	case "CMD-SHELL":
		if len(test) < 2 {
			return "", nil, false, fmt.Errorf("service %q: healthcheck: CMD-SHELL requires a command string", serviceKey)
		}
		return test[1], probepkg.ShellCommand(test[1]), false, nil
	case "CMD":
		if len(test) < 2 {
			return "", nil, false, fmt.Errorf("service %q: healthcheck: CMD requires a command", serviceKey)
		}
		return strings.Join(test[1:], " "), test[1:], false, nil
	default:
		joined := strings.Join(test, " ")
		return joined, probepkg.ShellCommand(joined), false, nil
	}
}

// headersFromArgv reads -H and --header pairs of an exec form command. Headers a probe may not carry are left out.
func headersFromArgv(argv []string) map[string]string {
	var out map[string]string
	for i := 0; i < len(argv); i++ {
		raw, joined := strings.CutPrefix(argv[i], "--header=")
		if !joined {
			if (argv[i] != "-H" && argv[i] != "--header") || i+1 >= len(argv) {
				continue
			}
			raw = argv[i+1] //nolint:gosec // i+1 is bounds checked above
			i++
		}
		name, value, found := strings.Cut(raw, ":")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if !found || probepkg.ValidateHeaders(map[string]string{name: value}) != nil {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[name] = value
	}
	if probepkg.ValidateHeaders(out) != nil {
		return nil
	}
	return out
}

// httpProbeFromCommand maps a curl/wget command onto an HTTP probe with
// the same semantics: curl follows redirects only with -L and accepts any
// status below 400 with -f; wget follows redirects by default; -k and
// --no-check-certificate skip TLS verification. ok is false for anything
// that is not a curl/wget call to a URL.
func httpProbeFromCommand(command string) (store.ServiceProbe, bool) {
	fields := strings.Fields(command)
	var tool string
	for _, f := range fields {
		base := f[strings.LastIndex(f, "/")+1:]
		if base == "curl" || base == "wget" {
			tool = base
			break
		}
	}
	if tool == "" {
		return store.ServiceProbe{}, false
	}
	match := healthcheckURLPattern.FindString(command)
	if match == "" {
		return store.ServiceProbe{}, false
	}
	u, err := url.Parse(match)
	if err != nil {
		return store.ServiceProbe{}, false
	}

	p := store.ServiceProbe{Path: u.Path}
	if p.Path == "" {
		p.Path = "/"
	}
	if u.Scheme == probepkg.SchemeHTTPS {
		p.Scheme = probepkg.SchemeHTTPS
	}
	if tool == "curl" {
		follow := hasFlag(fields, "-L", "--location", 'L')
		p.FollowRedirects = &follow
		if hasFlag(fields, "-f", "--fail", 'f') || hasFlag(fields, "", "--fail-with-body", 0) {
			p.ExpectedStatus = "200-399"
		}
		p.TLSSkipVerify = p.Scheme == probepkg.SchemeHTTPS && hasFlag(fields, "-k", "--insecure", 'k')
	} else {
		p.TLSSkipVerify = p.Scheme == probepkg.SchemeHTTPS && hasFlag(fields, "", "--no-check-certificate", 0)
	}
	return p, true
}

// hasFlag reports whether fields carries short, long, or letter inside a
// combined short-flag group such as -fsSL.
func hasFlag(fields []string, short, long string, letter byte) bool {
	for _, f := range fields {
		if (short != "" && f == short) || f == long {
			return true
		}
		if letter != 0 && len(f) > 1 && f[0] == '-' && f[1] != '-' && strings.IndexByte(f[1:], letter) >= 0 {
			return true
		}
	}
	return false
}

// parseComposeDuration treats "" as "not specified", matching
// internal/deploy's own parseDurationOrZero for app.yaml's health config.
// Compose's own duration suffixes (h/m/s/ms/us) are the same shape Go's
// time.ParseDuration accepts, so no separate parser is needed.
func parseComposeDuration(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("invalid duration %q: %w", s, err)
	}
	return d, nil
}

// toStoreHealth converts h into the shape ToDesiredServices stores. A
// healthcheck also drives liveness, so a service that hangs after cutover is
// restarted; healthcheck.disable or test NONE turns both off.
func (h *composeHealth) toStoreHealth() *store.ServiceHealth {
	if h == nil {
		return nil
	}
	p := h.ServiceProbe
	out := &store.ServiceHealth{Readiness: &p, ReadyTimeout: h.ReadyTimeout}
	if !h.fromHealthcheck {
		return out
	}
	live := p
	out.Liveness = &live
	if n := h.startupFailures(); n > 0 {
		startup := p
		startup.Failures, startup.Interval = n, h.startupInterval()
		out.Startup = &startup
	}
	return out
}

// startupInterval is the probe spacing the startup budget is counted in.
func (h *composeHealth) startupInterval() time.Duration {
	if h.Interval > 0 {
		return h.Interval
	}
	return composeDefaultInterval
}

// startupFailures sizes a startup probe to cover start_period plus the
// retries, so liveness stays off while the service boots. Zero means no
// start_period was declared and no startup probe is needed.
func (h *composeHealth) startupFailures() int {
	if h.StartPeriod <= 0 {
		return 0
	}
	interval := h.startupInterval()
	windows := int((h.StartPeriod + interval - 1) / interval)
	return windows + composeRetries(h.Failures)
}

// toSpecHealth converts h into app.yaml's string-duration shape for
// ExpandBuildService's git-sourced path.
func (h *composeHealth) toSpecHealth() *spec.Health {
	if h == nil {
		return nil
	}
	if h.TCP {
		// app.yaml has no tcp probe (the deploy gate's port connect covers it), but the ready budget must survive.
		if h.ReadyTimeout <= 0 {
			return nil
		}
		return &spec.Health{ReadyTimeout: durationToSpecString(h.ReadyTimeout)}
	}
	probe := func(failures int) *spec.Probe {
		return &spec.Probe{
			Path:            h.Path,
			Scheme:          h.Scheme,
			TLSSkipVerify:   h.TLSSkipVerify,
			FollowRedirects: h.FollowRedirects,
			ExpectedStatus:  spec.StatusCodes(h.ExpectedStatus),
			Exec:            spec.ExecCommand(h.Exec),
			Interval:        durationToSpecString(h.Interval),
			Timeout:         durationToSpecString(h.Timeout),
			Failures:        failures,
		}
	}
	out := &spec.Health{
		Readiness:    probe(h.Failures),
		ReadyTimeout: durationToSpecString(h.ReadyTimeout),
	}
	if h.fromHealthcheck {
		out.Liveness = probe(h.Failures)
		if n := h.startupFailures(); n > 0 {
			out.Startup = probe(n)
			out.Startup.Interval = durationToSpecString(h.startupInterval())
		}
	}
	return out
}

func durationToSpecString(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	return d.String()
}
