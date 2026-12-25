package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/frameworks"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	otelEndpointKey = "OTEL_EXPORTER_OTLP_ENDPOINT"
	otelHeadersKey  = "OTEL_EXPORTER_OTLP_HEADERS" //nolint:gosec // an env var name, not a credential
	otelProtocolKey = "OTEL_EXPORTER_OTLP_PROTOCOL"
	otelServiceKey  = "OTEL_SERVICE_NAME"
	otelDenoKey     = "OTEL_DENO"
	otelProtocol    = "http/protobuf"
	otelHeaderShown = "Authorization=Bearer <ingest key>" //nolint:gosec // placeholder, not a credential

	traceVarWillAdd = "will_add"
	traceVarAdded   = "added"
	traceVarUserSet = "user_set"

	traceSwitchAutomatic = "automatic"
	traceSwitchSDK       = "sdk"
)

// exporterKeys route spans somewhere. A user value in any of them means the
// app already exports, and adding ours could send either credential elsewhere.
var exporterKeys = []string{otelEndpointKey, "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", otelHeadersKey, "OTEL_EXPORTER_OTLP_TRACES_HEADERS"}

type traceSwitchVar struct {
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
	// Sensitive marks the variable stored as an app secret; its value is never returned.
	Sensitive bool   `json:"sensitive,omitempty"`
	State     string `json:"state"`
}

type traceSwitchIssue struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type traceSwitchSpans struct {
	Arrived    bool   `json:"arrived"`
	Since      string `json:"since"`
	LastSpanAt string `json:"last_span_at,omitempty"`
}

type traceSwitchRedeploy struct {
	// State is started, pending_approval, not_deployed or unchanged.
	State      string `json:"state"`
	DeployID   string `json:"deploy_id,omitempty"`
	ApprovalID string `json:"approval_id,omitempty"`
}

type traceSwitchResource struct {
	App             string               `json:"app"`
	Enabled         bool                 `json:"enabled"`
	EnabledAt       string               `json:"enabled_at,omitempty"`
	Runtime         string               `json:"runtime"`
	RuntimeSource   string               `json:"runtime_source"`
	Instrumentation string               `json:"instrumentation"`
	Note            string               `json:"note"`
	Endpoint        string               `json:"endpoint"`
	Vars            []traceSwitchVar     `json:"vars"`
	Blockers        []traceSwitchIssue   `json:"blockers"`
	Warnings        []traceSwitchIssue   `json:"warnings"`
	NeedsConfirm    bool                 `json:"needs_confirm"`
	PendingRedeploy bool                 `json:"pending_redeploy"`
	Spans           *traceSwitchSpans    `json:"spans,omitempty"`
	Redeploy        *traceSwitchRedeploy `json:"redeploy,omitempty"`
	Removed         []string             `json:"removed,omitempty"`
	Kept            []string             `json:"kept,omitempty"`
}

func valueSum(v string) string {
	// ref: 37ae8605123d
	s := sha256.Sum256([]byte(v))
	return hex.EncodeToString(s[:])
}

func traceHeaderValue(key string) string { return "Authorization=Bearer " + key }

var traceRuntimes = []string{"node", "deno", "bun", "python", "java", "dotnet", "go", "ruby", "php", "rust", "elixir"}

// imageRuntimes maps the last path segment of an official base image.
var imageRuntimes = map[string]string{
	"node": "node", "deno": "deno", "bun": "bun", "python": "python", "golang": "go",
	"eclipse-temurin": "java", "openjdk": "java", "amazoncorretto": "java",
	"aspnet": "dotnet", "ruby": "ruby", "php": "php", "rust": "rust", "elixir": "elixir",
}

func runtimeOfImage(image string) string {
	ref, _, _ := strings.Cut(image, "@")
	last := ref[strings.LastIndex(ref, "/")+1:]
	last, _, _ = strings.Cut(last, ":")
	return imageRuntimes[last]
}

func (rt *Router) detectTraceRuntime(ctx context.Context, svc store.DesiredService) string {
	if rt.deployAttempts != nil {
		if list, err := rt.deployAttempts.ListDeployAttempts(ctx, svc.Name); err == nil {
			for _, a := range list {
				for _, p := range frameworks.List() {
					if a.DetectedFramework != "" && strings.EqualFold(a.DetectedFramework, p.Name) {
						return p.Runtime
					}
				}
			}
		}
	}
	return runtimeOfImage(svc.Image)
}

// traceInstrumentation reports what env alone can do for a runtime. Only
// Deno ships a tracer in the runtime that an env var turns on; everything
// else needs code or files in the image, so setting env would be a guess.
func traceInstrumentation(runtime string) (kind, note string) {
	switch runtime {
	case "deno":
		return traceSwitchAutomatic, "Deno 2.4 or newer traces incoming and outgoing HTTP by itself once OTEL_DENO=true is set."
	case "node":
		return traceSwitchSDK, "Node.js needs an OpenTelemetry package in the app, for example @opentelemetry/auto-instrumentations-node loaded with NODE_OPTIONS. The switch does not set NODE_OPTIONS: the app would fail to start without the package."
	case "python":
		return traceSwitchSDK, "Python needs opentelemetry-distro and the OTLP exporter installed, and the start command wrapped with opentelemetry-instrument."
	case "java":
		return traceSwitchSDK, "Java needs the OpenTelemetry Java agent jar in the image and JAVA_TOOL_OPTIONS=-javaagent pointing at it, or an SDK in the code."
	case "dotnet":
		return traceSwitchSDK, ".NET needs the OpenTelemetry packages in the project, or the automatic instrumentation files in the image."
	case "go", "rust":
		return traceSwitchSDK, "Compiled apps need the OpenTelemetry SDK in the code."
	case "ruby", "php", "bun", "elixir":
		return traceSwitchSDK, "This runtime needs an OpenTelemetry SDK or extension added to the app."
	}
	return traceSwitchSDK, "The runtime is unknown. Unless the app already includes an OpenTelemetry SDK, no spans will be sent."
}

func parseTraceEndpoint(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("endpoint must be an http or https URL without credentials, query or fragment")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func loopbackEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	h := u.Hostname()
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}

// publicHTTPEndpoint reports plain http to a name or address outside a private network.
func publicHTTPEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "http" || loopbackEndpoint(endpoint) {
		return false
	}
	h := u.Hostname()
	if ip := net.ParseIP(h); ip != nil {
		return !ip.IsPrivate() && !ip.IsLinkLocalUnicast()
	}
	return strings.Contains(h, ".") && !strings.HasSuffix(h, ".internal") && !strings.HasSuffix(h, ".local")
}

// userEnvKeys lists every variable the app already gets from somewhere,
// app level or inherited. It errors rather than guess: a miss would overwrite.
func (rt *Router) userEnvKeys(ctx context.Context, svc store.DesiredService) (map[string]bool, error) {
	keys := map[string]bool{}
	for k := range svc.Env {
		keys[k] = true
	}
	for _, k := range store.SecretEnvNames(svc.SecretEnv) {
		keys[k] = true
	}
	for k := range svc.VaultEnv {
		keys[k] = true
	}
	for _, e := range rt.boundEnvEntries(ctx, &svc, boundReveal{}) {
		keys[e.Key] = true
	}
	var env store.Environment
	if svc.EnvironmentID != "" && rt.environments != nil {
		e, err := rt.environments.GetEnvironment(ctx, svc.EnvironmentID)
		if err != nil && !errors.Is(err, store.ErrEnvironmentNotFound) {
			return nil, fmt.Errorf("load environment: %w", err)
		}
		env = e
	}
	projectID := svc.ProjectID
	if projectID == "" {
		projectID = env.ProjectID
	}
	if projectID == "" || rt.projects == nil || rt.environments == nil || rt.organizations == nil {
		return keys, nil
	}
	project, err := rt.projects.GetProject(ctx, projectID)
	if errors.Is(err, store.ErrProjectNotFound) {
		return keys, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load project: %w", err)
	}
	shared, err := rt.resolveEffectiveSharedEnv(ctx, project, env)
	if err != nil {
		return nil, err
	}
	for k := range shared {
		keys[k] = true
	}
	return keys, nil
}

// traceSwitchPlan is one evaluation of an app against the switch.
type traceSwitchPlan struct {
	res    traceSwitchResource
	state  *store.TraceSwitch
	key    string
	header bool // the app's header secret is the one the switch wrote
}

// planTraceSwitch compares what the switch would set with what the app has.
func (rt *Router) planTraceSwitch(ctx context.Context, st traceSwitchStore, svc store.DesiredService, runtime, endpoint, fallbackEndpoint string) (traceSwitchPlan, error) {
	p := traceSwitchPlan{}
	if err := secrets.AppNamespace(svc.Name); err != nil {
		return p, err
	}
	state, err := st.GetTraceSwitch(ctx, svc.Name)
	if err != nil {
		return p, err
	}
	p.state = state
	res := &p.res
	*res = traceSwitchResource{App: svc.Name, Enabled: state != nil, Vars: []traceSwitchVar{}, Blockers: []traceSwitchIssue{}, Warnings: []traceSwitchIssue{}}

	res.Runtime, res.RuntimeSource = runtime, "chosen"
	if res.Runtime == "" && state != nil {
		res.Runtime = state.Runtime
	}
	if res.Runtime == "" {
		res.Runtime, res.RuntimeSource = rt.detectTraceRuntime(ctx, svc), "detected"
	}
	if res.Runtime == "" {
		res.Runtime, res.RuntimeSource = "unknown", "unknown"
	}
	res.Instrumentation, res.Note = traceInstrumentation(res.Runtime)

	exists, err := rt.secrets.Exists(ctx, traceIngestSecretsKey(svc.Name), traceIngestKeyName)
	if err != nil {
		return p, fmt.Errorf("check ingest key: %w", err)
	}
	if exists {
		if p.key, err = rt.secrets.Resolve(ctx, traceIngestSecretsKey(svc.Name), traceIngestKeyName); err != nil {
			return p, fmt.Errorf("read ingest key: %w", err)
		}
	}
	// A key about to be minted never follows a stored endpoint; pass it again.
	res.Endpoint = endpoint
	if res.Endpoint == "" && state != nil && p.key != "" {
		res.Endpoint = state.Endpoint
	}
	if res.Endpoint == "" {
		res.Endpoint = fallbackEndpoint
	}
	have, err := rt.userEnvKeys(ctx, svc)
	if err != nil {
		return p, err
	}
	headerStale := false
	if state != nil && state.HeaderSum != "" && slices.Contains(store.SecretEnvNames(svc.SecretEnv), otelHeadersKey) {
		cur, err := rt.secrets.Resolve(ctx, svc.Name, otelHeadersKey)
		if err != nil {
			return p, fmt.Errorf("read %s: %w", otelHeadersKey, err)
		}
		p.header = valueSum(cur) == state.HeaderSum
		headerStale = p.header && (p.key == "" || cur != traceHeaderValue(p.key))
	}
	ours := func(k string) bool {
		if state == nil {
			return false
		}
		if k == otelHeadersKey {
			return p.header
		}
		wrote, ok := state.Env[k]
		cur, set := svc.Env[k]
		return ok && set && wrote == cur
	}

	want := []traceSwitchVar{
		{Name: otelEndpointKey, Value: res.Endpoint},
		{Name: otelProtocolKey, Value: otelProtocol},
		{Name: otelHeadersKey, Value: otelHeaderShown, Sensitive: true},
		{Name: otelServiceKey, Value: svc.Name},
	}
	if res.Instrumentation == traceSwitchAutomatic {
		want = append(want, traceSwitchVar{Name: otelDenoKey, Value: "true"})
	}
	for _, v := range want {
		switch {
		case ours(v.Name):
			v.State = traceVarAdded
			if (v.Sensitive && headerStale) || (!v.Sensitive && svc.Env[v.Name] != v.Value) {
				v.State = traceVarWillAdd
			}
		case have[v.Name]:
			v.State, v.Value = traceVarUserSet, ""
		default:
			v.State = traceVarWillAdd
		}
		res.Vars = append(res.Vars, v)
	}

	block := func(code, msg string) {
		res.Blockers = append(res.Blockers, traceSwitchIssue{Code: code, Message: msg})
	}
	warn := func(code, msg string) {
		res.Warnings = append(res.Warnings, traceSwitchIssue{Code: code, Message: msg})
	}
	var taken []string
	for _, k := range exporterKeys {
		if have[k] && !ours(k) {
			taken = append(taken, k)
		}
	}
	if len(taken) > 0 {
		block("exporter_configured", "the app already configures its exporter ("+strings.Join(taken, ", ")+"); the switch never overwrites it. Remove those variables first, or keep your own setup")
	}
	for _, k := range []string{otelProtocolKey, "OTEL_EXPORTER_OTLP_TRACES_PROTOCOL"} {
		if strings.EqualFold(strings.TrimSpace(svc.Env[k]), "grpc") {
			block("grpc_protocol", k+" is grpc, and this endpoint accepts OTLP over HTTP only")
		}
	}
	if rt.isStaticSiteApp(ctx, svc.Name) {
		block("static_site", "a static site has no running process to send traces")
	}
	if mode, envName := rt.secretPolicyMode(ctx, svc.EnvironmentID); mode == runtimesettings.SecretRefModeEnforce {
		block("secret_policy", secretPolicyRule(mode, envName)+": the switch cannot store the key as a literal secret here")
	}
	if res.Endpoint == "" {
		block("endpoint_unset", "no default endpoint: set the primary domain in the ingress settings, or pass an endpoint")
	}
	if publicHTTPEndpoint(res.Endpoint) {
		warn("insecure_endpoint", "the endpoint is plain http on a public host, so the ingest key travels unencrypted")
	}
	if strings.EqualFold(strings.TrimSpace(svc.Env["OTEL_SDK_DISABLED"]), "true") {
		warn("sdk_disabled", "OTEL_SDK_DISABLED is true, so the app's SDK sends nothing")
	}
	if strings.EqualFold(strings.TrimSpace(svc.Env["OTEL_TRACES_EXPORTER"]), "none") {
		warn("exporter_none", "OTEL_TRACES_EXPORTER is none, so no traces are exported")
	}
	if loopbackEndpoint(res.Endpoint) {
		warn("loopback_endpoint", "the endpoint is a loopback address the app's container cannot reach; give an endpoint with a name or address it can")
	}
	if state != nil && state.HeaderSum != "" && !p.header {
		warn("header_changed", otelHeadersKey+" was changed or removed after the switch set it")
	}
	if headerStale {
		warn("stale_key", "the ingest key was rotated or removed, so the app's exporter is refused; turn the switch on again to update it")
	}

	if rt.environments != nil && svc.EnvironmentID != "" {
		env, err := rt.environments.GetEnvironment(ctx, svc.EnvironmentID)
		if err != nil && !errors.Is(err, store.ErrEnvironmentNotFound) {
			return p, fmt.Errorf("load environment: %w", err)
		}
		res.NeedsConfirm = env.Protected
	}
	if state != nil {
		res.EnabledAt = state.EnabledAt.UTC().Format(time.RFC3339)
		res.PendingRedeploy = svc.EnvDirty
		spans, err := rt.traces.ListTraces(ctx, telemetry.TraceFilter{ResourceID: "service:" + svc.Name, From: state.EnabledAt, Limit: 1})
		if err != nil {
			return p, fmt.Errorf("check spans: %w", err)
		}
		res.Spans = &traceSwitchSpans{Since: res.EnabledAt}
		if len(spans) > 0 {
			res.Spans.Arrived = true
			res.Spans.LastSpanAt = time.Unix(0, spans[0].StartNs).UTC().Format(time.RFC3339)
		}
	}
	return p, nil
}
