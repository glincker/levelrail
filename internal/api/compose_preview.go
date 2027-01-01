package api

import (
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/lazyre"
)

// composePreviewMaxBytes bounds a pasted or uploaded compose file.
const composePreviewMaxBytes = 1 << 20

var secretEnvKey = lazyre.New(`(?i)(PASSWORD|PASSWD|SECRET|TOKEN|PRIVATE|API_?KEY|_KEY$)`)

type composePreviewEnv struct {
	Key       string `json:"key"`
	Value     string `json:"value,omitempty"`
	Secret    bool   `json:"secret,omitempty"`
	Generated bool   `json:"generated,omitempty"`
	Required  bool   `json:"required,omitempty"`
}

type composePreviewService struct {
	Key              string               `json:"key"`
	Image            string               `json:"image,omitempty"`
	Build            bool                 `json:"build,omitempty"`
	Port             int                  `json:"port,omitempty"`
	Domain           string               `json:"domain,omitempty"`
	Volumes          []string             `json:"volumes,omitempty"`
	BindMounts       []string             `json:"bind_mounts,omitempty"`
	Env              []composePreviewEnv  `json:"env,omitempty"`
	DependsOn        []string             `json:"depends_on,omitempty"`
	DependsOnHealthy []string             `json:"depends_on_healthy,omitempty"`
	Profiles         []string             `json:"profiles,omitempty"`
	Healthcheck      string               `json:"healthcheck,omitempty"`
	Ports            []composePreviewPort `json:"ports,omitempty"`
}

type composePreviewResponse struct {
	Valid     bool                    `json:"valid"`
	Errors    []string                `json:"errors,omitempty"`
	Services  []composePreviewService `json:"services"`
	Profiles  []string                `json:"profiles,omitempty"`
	Skipped   []string                `json:"skipped_services,omitempty"`
	Notices   []composeNoticeResult   `json:"notices,omitempty"`
	Warnings  []string                `json:"warnings,omitempty"`
	NeedsRoot bool                    `json:"needs_root,omitempty"`
	// Verdict is the worst item: ok, choice (something to decide) or blocked (a deploy would refuse).
	Verdict   string               `json:"verdict"`
	Items     []composeVerdictItem `json:"items,omitempty"`
	NextSteps []composeNextStep    `json:"next_steps,omitempty"`
	// Findings are the compose doctor's problems with their fix options.
	Findings []compose.Finding `json:"findings,omitempty"`
}

// handlePreviewCompose handles POST /api/v1/compose/preview: parses and
// validates a compose file without saving anything, for the import wizard.
// A file that fails validation is still a 200 with valid=false and every
// error, so the wizard can list them all at once.
func (rt *Router) handlePreviewCompose(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, composePreviewMaxBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "compose file is larger than 1 MiB")
		return
	}
	envelope, ok := splitComposeEnvelope(w, r, body)
	if !ok {
		return
	}
	body = []byte(envelope.ComposeYAML)
	target := composePreviewTarget{sent: envelope.Choices}
	// ?app= previews a redeploy; only a stack the store holds and the caller may deploy counts as existing.
	existing := false
	app := r.URL.Query().Get("app")
	if app == "" {
		app = envelope.App
	}
	if app != "" {
		if !rt.authorizeRefs(w, r, AbilityDeploy, notFoundAs(http.StatusNotFound, "app not found"), appRef(app)) {
			return
		}
		members, err := rt.appGroups.ListServicesByApp(r.Context(), app)
		if err != nil {
			rt.internalError(w, "api: compose preview: list services failed", err, slog.String("name", app))
			return
		}
		existing = len(members) > 0
		target.app, target.members = app, members
	}
	out := previewCompose(body, splitProfiles(r.URL.Query().Get("profiles")), existing)
	out.Notices = append(out.Notices, rt.previewComposeModels(r, previewModelUses(body, out.Skipped))...)
	if err := rt.judgeComposePreview(r, body, target, &out); err != nil {
		rt.internalError(w, "api: compose preview: check port choices failed", err, slog.String("name", target.app))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// doctorFindings drops findings of services the selected profiles skip. A file
// the doctor cannot read has none; the parse errors already explain it.
func doctorFindings(body []byte, skipped []string) []compose.Finding {
	report, err := compose.Diagnose(body)
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(report.Findings, func(f compose.Finding) bool { return slices.Contains(skipped, f.Service) })
}

// withoutRepeatedWarnings removes warnings and warning notices that say what a finding already says.
func withoutRepeatedWarnings(out composePreviewResponse) composePreviewResponse {
	repeats := func(msg string) bool {
		return slices.ContainsFunc(out.Findings, func(f compose.Finding) bool {
			return strings.Contains(msg, f.Message) && (f.Service == "" || strings.Contains(msg, strconv.Quote(f.Service)))
		})
	}
	out.Warnings = slices.DeleteFunc(out.Warnings, repeats)
	out.Notices = slices.DeleteFunc(out.Notices, func(n composeNoticeResult) bool { return repeats(n.Message) })
	return out
}

func previewCompose(body []byte, profiles []string, existing bool) composePreviewResponse {
	out := composePreviewResponse{Services: []composePreviewService{}}
	f, err := compose.Parse(body)
	if err != nil {
		out.Errors = []string{err.Error()}
		out.Findings = doctorFindings(body, nil)
		return out
	}
	f.TolerateUndeclaredNetworks = existing
	out.Profiles = f.Profiles()
	out.Skipped, err = f.ApplyProfiles(profiles)
	if err != nil {
		out.Errors = append(out.Errors, err.Error())
	}
	for _, n := range f.Notices() {
		out.Notices = append(out.Notices, composeFileNotice(n))
	}
	keys := make([]string, 0, len(f.Services))
	for k := range f.Services {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		svc := previewService(k, f.Services[k], f.Domains[k])
		out.NeedsRoot = out.NeedsRoot || len(svc.BindMounts) > 0
		out.Services = append(out.Services, svc)
	}
	if verr := f.Validate(); verr != nil {
		out.Errors = append(out.Errors, splitValidationErrors(verr.Error())...)
	}
	if len(out.Errors) == 0 {
		out.Warnings = translationWarnings(body, profiles, existing)
	}
	out.Valid = len(out.Errors) == 0
	out.Findings = doctorFindings(body, out.Skipped)
	return withoutRepeatedWarnings(out)
}

// previewModelUses leaves out services the selected profiles skip.
func previewModelUses(body []byte, skipped []string) []compose.ModelUse {
	f, err := compose.Parse(body)
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(f.ModelUses, func(u compose.ModelUse) bool { return slices.Contains(skipped, u.Service) })
}

func previewService(key string, svc compose.Service, domain string) composePreviewService {
	v := composePreviewService{
		Key: key, Image: svc.Image, Build: svc.Build != nil, Domain: domain,
		DependsOn: svc.DependsOn, DependsOnHealthy: svc.DependsOnHealthy, Profiles: svc.Profiles,
	}
	if len(svc.Ports) > 0 {
		v.Port = svc.Ports[0].ContainerPort
	}
	for _, vol := range svc.Volumes {
		if vol.HostPath != "" {
			v.BindMounts = append(v.BindMounts, vol.HostPath+":"+vol.ContainerPath)
			continue
		}
		v.Volumes = append(v.Volumes, vol.Name+":"+vol.ContainerPath)
	}
	if svc.Healthcheck != nil {
		v.Healthcheck = strings.Join(svc.Healthcheck.Test, " ")
	}
	envKeys := make([]string, 0, len(svc.Environment))
	for k := range svc.Environment {
		envKeys = append(envKeys, k)
	}
	sort.Strings(envKeys)
	for _, k := range envKeys {
		v.Env = append(v.Env, previewEnv(k, svc.Environment[k], domain != ""))
	}
	return v
}

func previewEnv(key, value string, hasDomain bool) composePreviewEnv {
	e := composePreviewEnv{Key: key, Value: value, Secret: secretEnvKey.MatchString(key)}
	for _, mv := range compose.FindMagicVars(value) {
		switch {
		case mv.Generatable:
			e.Generated = true
		case mv.IsDomain() && hasDomain:
		case !mv.HasDefault:
			e.Required = true
		}
	}
	if e.Secret && !e.Generated && !e.Required && value != "" {
		e.Value = ""
	}
	if e.Value != "" && len(compose.FindMagicVars(e.Value)) == 0 {
		e.Value, _ = envredact.Value(key, e.Value, nil)
	}
	return e
}

func splitValidationErrors(msg string) []string {
	parts := strings.Split(msg, "\n  - ")
	if len(parts) > 1 {
		return parts[1:]
	}
	return parts
}

// translationWarnings runs the real translation with stand-in secrets to
// surface healthchecks that cannot become readiness probes.
func translationWarnings(body []byte, profiles []string, existing bool) []string {
	f, err := compose.Parse(body)
	if err != nil {
		return nil
	}
	f.TolerateUndeclaredNetworks = existing
	if _, err := f.ApplyProfiles(profiles); err != nil {
		return nil
	}
	if _, _, err := compose.ResolveMagicVars(f, detectionGenerate, detectionPersist); err != nil {
		return []string{err.Error()}
	}
	_, warnings, err := compose.ToDesiredServices("preview", f)
	if err != nil {
		return []string{err.Error()}
	}
	return warnings
}
