package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	goruntime "runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/appaddr"
	"github.com/glincker/levelrail/internal/certflow"
	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envDiagnoseOOMFactor   = "APP_DIAGNOSE_OOM_FACTOR"
	envDiagnoseProbeBudget = "APP_DIAGNOSE_PROBE_TIMEOUT"
	defaultProbeBudget     = 4 * time.Second
	maxProcNetBytes        = 256 << 10
)

// diagnoseFacts gathers structured observations for the typed rules. Every
// probe is best effort: a missing runtime or a stopped container just leaves
// that fact unknown.
func (rt *Router) diagnoseFacts(ctx context.Context, svc *store.DesiredService, buildFailed bool) diagnose.Facts {
	f := diagnose.Facts{
		Port:        svc.Port,
		OOMFactor:   envFloatOr(envDiagnoseOOMFactor, 0),
		EnvKeys:     configuredEnvKeys(svc),
		BuildFailed: buildFailed,
		Databases:   rt.diagnoseDatabaseFacts(ctx, svc),
	}
	if svc.Health != nil && svc.Health.Readiness != nil {
		f.HealthPath = svc.Health.Readiness.Path
	}
	if svc.Resources != nil {
		f.MemoryBytes = svc.Resources.MemoryBytes
	}
	if rt.isLocalNode(svc.NodeID) {
		f.NodeArch = goruntime.GOARCH
	}
	if buildFailed {
		rt.addBuildSourceFacts(ctx, svc.Name, &f)
	}
	if !buildFailed {
		rt.addOriginFacts(ctx, svc, &f)
		f.Addresses = rt.diagnoseAddressFacts(ctx, svc.Name)
	}
	if rt.execRuntime == nil || buildFailed {
		return f
	}
	runtime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		rt.logger.Warn("api: diagnose facts: resolve node runtime failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
		return f
	}
	pctx, cancel := context.WithTimeout(ctx, envDurationOr(envDiagnoseProbeBudget, defaultProbeBudget))
	defer cancel()
	container := application.ContainerName(svc.Name, application.NameImage(*svc), svc.RestartNonce)

	// Names the likely port when the container's sockets cannot be read.
	f.ExposedPorts = tcpPorts(rt.imageExposedPorts(pctx, runtime, svc.Image))

	running := false
	var finished time.Time
	if ins, ok := runtime.(docker.ExitStateInspector); ok {
		if st, ierr := ins.InspectExitState(pctx, container); ierr == nil && st != nil {
			running = st.Running
			f.OOMKilled = st.OOMKilled
			if !st.Running {
				f.HasExit, f.ExitCode = true, st.ExitCode
				finished = st.FinishedAt
				f.ExitedAt = finished
			}
		}
	}
	if f.HasExit && rt.isLocalNode(svc.NodeID) {
		f.KernelFault = rt.kernelFaultAt(ctx, svc.Name, finished)
	}
	if f.HasExit && f.ExitCode == 137 {
		f.ForcedStop = rt.forcedStopOf(ctx, svc.Name, container, finished)
	}
	if running && svc.ExecEnabled {
		f.ListeningPorts = rt.listeningPorts(pctx, runtime, container)
	}
	return f
}

// diagnoseDatabaseFacts names only the databases the app's own settings reference.
func (rt *Router) diagnoseDatabaseFacts(ctx context.Context, svc *store.DesiredService) []diagnose.DatabaseFact {
	var names []string
	for _, ref := range svc.DatabaseEnv {
		names = append(names, ref.Database)
	}
	if a := svc.DatabaseAttachment; a != nil {
		names = append(names, a.DatabaseName)
	}
	slices.Sort(names)
	var out []diagnose.DatabaseFact
	for _, n := range slices.Compact(names) {
		if host, ok := rt.linkedDatabaseHost(ctx, "", store.DatabaseEnvRef{Database: n}, svc.NodeID); ok {
			out = append(out, diagnose.DatabaseFact{Name: n, Host: host})
		}
	}
	return out
}

// diagnoseAddressFacts reads plain variables only, and names no other app:
// the diagnosis reader may not be allowed to see it.
func (rt *Router) diagnoseAddressFacts(ctx context.Context, app string) []diagnose.AddressFact {
	w, err := rt.loadAddressWorld(ctx)
	if err != nil {
		rt.logger.Warn("api: diagnose facts: read app addresses failed", slog.String("error", err.Error()), slog.String("name", app))
		return nil
	}
	var out []diagnose.AddressFact
	for _, f := range appaddr.Analyze(w.world) {
		if f.App == app && f.Severity != appaddr.SeverityInfo {
			out = append(out, diagnose.AddressFact{Key: f.Key, Host: f.Host, Port: f.Port})
		}
	}
	return out
}

// tcpPorts turns image EXPOSE entries such as "8080/tcp" into port numbers.
func tcpPorts(exposed []string) []int {
	var out []int
	for _, e := range exposed {
		num, proto, _ := strings.Cut(e, "/")
		if n, err := strconv.Atoi(num); err == nil && (proto == "" || proto == spec.PortProtocolTCP) {
			out = append(out, n)
		}
	}
	return out
}

// listeningPorts reads the container's own socket tables, which needs a
// running container and exec access to be enabled for the app.
func (rt *Router) listeningPorts(ctx context.Context, runtime docker.Runtime, container string) []int {
	ports, _ := rt.readListeningPorts(ctx, runtime, container)
	return ports
}

// readListeningPorts reports ok=false when no socket table could be read,
// as in an image with no cat, so callers can tell that from "nothing listens".
func (rt *Router) readListeningPorts(ctx context.Context, runtime docker.Runtime, container string) ([]int, bool) {
	state, err := runtime.InspectByName(ctx, container)
	if err != nil || state == nil || !state.Running {
		return nil, false
	}
	var tables []string
	for _, path := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		out, rerr := runtime.Exec(ctx, state.ID, []string{"cat", path})
		if rerr != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(out, maxProcNetBytes))
		_ = out.Close()
		if !strings.Contains(string(b), "local_address") {
			continue
		}
		tables = append(tables, string(b))
	}
	if len(tables) == 0 {
		return nil, false
	}
	return diagnose.ParseListeningPorts(tables...), true
}

func (rt *Router) isLocalNode(nodeID string) bool {
	return nodeID == "" || nodeID == rt.localNodeID
}

// canonicalNodeID maps the "local" alias to the control plane's stored id, "" without mesh.
func (rt *Router) canonicalNodeID(id string) string {
	if id == localNodeLabel {
		return rt.localNodeID
	}
	return id
}

// pinnedNodeID is canonicalNodeID for fields where "" means "pick one", so it never yields "".
func (rt *Router) pinnedNodeID(id string) string {
	if id == localNodeLabel && rt.localNodeID != "" {
		return rt.localNodeID
	}
	return id
}

// aliasLocalNodePath applies the "local" alias to /nodes/{id} routes before authz reads the id.
func (rt *Router) aliasLocalNodePath(r *http.Request) {
	if r.PathValue("id") == localNodeLabel && rt.localNodeID != "" && strings.Contains(r.Pattern, "/nodes/{id}") {
		r.SetPathValue("id", rt.localNodeID)
	}
}

func configuredEnvKeys(svc *store.DesiredService) []string {
	seen := map[string]bool{}
	for k, v := range svc.Env {
		if v != "" {
			seen[k] = true
		}
	}
	for _, ref := range svc.SecretEnv {
		seen[ref.Name] = true
	}
	for k := range svc.VaultEnv {
		seen[k] = true
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// provesOrigin accepts only a live certificate whose signer is known. A custom or unrecognized one may be
// self-signed and its chain is not checked here, so it proves nothing about the domain.
func provesOrigin(st domainCertStatusResource, now time.Time) bool {
	return st.State == certFlowIssued && !st.Staging && st.Kind.Trusted() &&
		st.Kind != certflow.KindCustom && st.Kind != certflow.KindOther &&
		st.NotAfter != nil && st.NotAfter.After(now)
}

// addOriginFacts takes the public origin only from the app's configured domains,
// and only one that serves a certificate from a public CA. Unknown means no origin.
func (rt *Router) addOriginFacts(ctx context.Context, svc *store.DesiredService, f *diagnose.Facts) {
	if rt.ingressSettings == nil || rt.certs == nil {
		return
	}
	var origin string
	for _, d := range svc.Domains {
		if ingress.IsWildcardDomain(d) {
			continue
		}
		st, err := rt.domainCertStatus(ctx, d)
		if err == nil && provesOrigin(st, time.Now()) {
			origin = "https://" + strings.ToLower(d)
			break
		}
	}
	if origin == "" {
		return
	}
	if svc.ProjectID != "" && rt.projects != nil {
		project, err := rt.projects.GetProject(ctx, svc.ProjectID)
		if err != nil {
			return
		}
		shared, err := rt.resolveEffectiveSharedEnv(ctx, project, store.Environment{ID: svc.EnvironmentID})
		if err != nil {
			return
		}
		for k := range shared {
			f.SharedEnvKeys = append(f.SharedEnvKeys, k)
		}
	}
	f.VerifiedOrigin = origin
}

func envFloatOr(key string, def float64) float64 {
	if f, err := strconv.ParseFloat(os.Getenv(key), 64); err == nil && f > 0 {
		return f
	}
	return def
}

func envDurationOr(key string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(os.Getenv(key)); err == nil && d > 0 {
		return d
	}
	return def
}
