package api

import (
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/envsensitive"
	"github.com/glincker/levelrail/internal/store"
)

// handleSaveProjectAsTemplate saves every app of a project as one reusable
// custom template. Secret values, database and vault links, labels and
// domains never enter it.
func (rt *Router) handleSaveProjectAsTemplate(w http.ResponseWriter, r *http.Request) {
	// ref: 527e412743b8
	var req saveAppAsTemplateRequest
	if !decodeReq(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	proj, ok := rt.exportProject(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	svcs, err := rt.apps.ListDesiredServicesByProject(r.Context(), proj.ID)
	if err != nil {
		rt.internalError(w, "api: save project as template: list apps failed", err, slog.String("id", proj.ID))
		return
	}
	// Saving mirrors the single-app save, so one app the caller cannot write refuses the whole save.
	refs := make([]resourceRef, 0, len(svcs))
	for _, s := range svcs {
		refs = append(refs, appRef(s.Name))
	}
	var denied *resourceRef
	for _, ability := range []string{AbilityRead, AbilityWrite} {
		d, err := rt.firstDeniedRef(r, ability, refs)
		if err != nil {
			rt.internalError(w, "api: save project as template: authorize apps failed", err, slog.String("id", proj.ID))
			return
		}
		if d != nil {
			denied = d
			break
		}
	}
	if denied != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if len(svcs) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "project has no apps to save")
		return
	}
	clean := make([]store.DesiredService, 0, len(svcs))
	for _, s := range svcs {
		clean = append(clean, templateSafeService(s))
	}
	body, err := compose.FromDesiredServices(proj.Name, clean)
	if err != nil {
		rt.internalError(w, "api: save project as template: derive compose failed", err, slog.String("id", proj.ID))
		return
	}
	id, err := newCustomTemplateID()
	if err != nil {
		rt.internalError(w, "api: save project as template: generate id failed", err, slog.String("id", proj.ID))
		return
	}
	_, principalID, _, perr := rt.callerPrincipal(r)
	if perr != nil {
		principalID = ""
	}
	team, terr := rt.projectTemplateTeam(r.Context(), proj.ID)
	if terr != nil {
		rt.internalError(w, "api: save project as template: resolve team failed", terr, slog.String("id", proj.ID))
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	tpl := store.CustomTemplate{
		ID: id, Name: req.Name, Description: req.Description, Compose: body,
		SourceApp: proj.Name, CreatedBy: principalID, CreatedAt: now, UpdatedAt: now,
		TeamID: team, SourceProjectID: proj.ID,
	}
	if err := rt.customTemplates.SaveCustomTemplate(r.Context(), tpl); err != nil {
		rt.internalError(w, "api: save project as template: save failed", err, slog.String("id", proj.ID))
		return
	}
	writeJSON(w, http.StatusCreated, customTemplateDetail{
		ID: tpl.ID, Name: tpl.Name, Description: tpl.Description, SourceApp: tpl.SourceApp,
		Compose: tpl.Compose, RequiresConfiguration: composeNeedsConfiguration(tpl.Compose),
		RequiredEnvKeys: requiredEnvKeys(tpl.Compose), CreatedAt: tpl.CreatedAt,
	})
}

// templateSafeService strips what is instance specific or sensitive.
// Plain env entries that look secret become key-only secret refs, so the
// exporter writes a placeholder, never the value.
func templateSafeService(s store.DesiredService) store.DesiredService {
	out := s
	out.Domains, out.Labels, out.Files = nil, nil, nil
	out.HostPort, out.PublishedPorts = nil, nil
	out.Command = templateSafeArgv(s.Name, "COMMAND", s.Command)
	out.Entrypoint = templateSafeArgv(s.Name, "ENTRYPOINT", s.Entrypoint)
	out.Health = templateSafeHealth(s.Name, s.Health)
	secrets := make(map[string]bool, len(s.SecretEnv))
	out.SecretEnv = append([]store.SecretEnvRef(nil), s.SecretEnv...)
	for _, ref := range s.SecretEnv {
		secrets[ref.Name] = true
	}
	out.Env = make(map[string]string, len(s.Env))
	for k, v := range s.Env {
		if envredact.SensitiveName(k) || envredact.SensitiveValue(k, v) || envsensitive.URLCredentials(v) {
			if !secrets[k] {
				out.SecretEnv = append(out.SecretEnv, store.SecretEnvRef{Name: k})
				secrets[k] = true
			}
			continue
		}
		out.Env[k] = v
	}
	return out
}

// templateSafeHealth leaves out a check whose command or path carries a
// secret: a health check cannot ask the installer for a value.
func templateSafeHealth(service string, h *store.ServiceHealth) *store.ServiceHealth {
	if h == nil {
		return nil
	}
	out := *h
	safe := func(p *store.ServiceProbe) *store.ServiceProbe {
		if p == nil || !slices.Equal(templateSafeArgv(service, "HEALTH", p.Exec), p.Exec) {
			return nil
		}
		if p.Path != "" && !slices.Equal(templateSafeArgv(service, "HEALTH", []string{p.Path}), []string{p.Path}) {
			return nil
		}
		return p
	}
	out.Readiness, out.Liveness, out.Startup = safe(h.Readiness), safe(h.Liveness), safe(h.Startup)
	return &out
}
