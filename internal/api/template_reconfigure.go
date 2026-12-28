package api

import (
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const reconfigureMask = "(hidden)"

type reconfigureField struct {
	Key         string `json:"key"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	Secret      bool   `json:"secret,omitempty"`
	// Value is never sent for a secret.
	Value     string `json:"value,omitempty"`
	Generated bool   `json:"generated,omitempty"`
	Editable  bool   `json:"editable"`
	File      bool   `json:"file,omitempty"`
}

type reconfigureDomain struct {
	Service     string `json:"service"`
	Description string `json:"description,omitempty"`
	Value       string `json:"value"`
}

type reconfigureForm struct {
	AppID      string              `json:"app_id"`
	TemplateID string              `json:"template_id"`
	Revision   int                 `json:"revision"`
	Fields     []reconfigureField  `json:"fields"`
	Domains    []reconfigureDomain `json:"domains"`
}

type reconfigureRequest struct {
	Env     map[string]string `json:"env,omitempty"`
	Domains map[string]string `json:"domains,omitempty"`
	// Revision refuses a change planned against an older file.
	Revision int  `json:"revision,omitempty"`
	DryRun   bool `json:"dry_run,omitempty"`
}

type reconfigureChange struct {
	Key  string `json:"key"`
	Path string `json:"path"`
	From string `json:"from"`
	To   string `json:"to"`
}

type reconfigureResult struct {
	AppID   string              `json:"app_id"`
	Applied bool                `json:"applied"`
	Changes []reconfigureChange `json:"changes"`
	Kept    []string            `json:"kept,omitempty"`
	Deploy  any                 `json:"deploy,omitempty"`
}

func (rt *Router) registerTemplateReconfigureRoutes(mux *http.ServeMux) {
	// ref: 4957475f425e
	// The template install form, filled in with current values.
	mux.HandleFunc("GET /api/v1/apps/{name}/template-reconfigure", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetTemplateReconfigure))
	// Applies changed template values, or previews the diff with dry_run.
	mux.HandleFunc("POST /api/v1/apps/{name}/template-reconfigure", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleApplyTemplateReconfigure))
}

// loadReconfigure finds the installed file and its manifest; it writes its own error on false.
func (rt *Router) loadReconfigure(w http.ResponseWriter, r *http.Request, appID string) (store.ComposeRevision, catalog.Manifest, bool) {
	rev, _, ok := rt.latestComposeRevision(w, r, appID)
	if !ok {
		return store.ComposeRevision{}, catalog.Manifest{}, false
	}
	tpl, found := rt.templateWithManifest(r.Context(), rev.TemplateID)
	if rev.TemplateID == "" || !found || tpl.Manifest == nil {
		writeError(w, http.StatusNotFound, "this app was not installed from a template with settings")
		return store.ComposeRevision{}, catalog.Manifest{}, false
	}
	return rev, *tpl.Manifest, true
}

// handleGetTemplateReconfigure handles GET /api/v1/apps/{name}/template-reconfigure: the install form, filled in.
func (rt *Router) handleGetTemplateReconfigure(w http.ResponseWriter, r *http.Request) {
	appID := r.PathValue("name")
	rev, m, ok := rt.loadReconfigure(w, r, appID)
	if !ok {
		return
	}
	answers, domains, err := m.InstalledAnswers([]byte(rev.Compose))
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	out := reconfigureForm{AppID: appID, TemplateID: rev.TemplateID, Revision: rev.Revision, Fields: []reconfigureField{}, Domains: []reconfigureDomain{}}
	for _, a := range answers {
		f := reconfigureField{Key: a.Key, Label: a.Label, Description: a.Description, Secret: a.Secret, Generated: a.Generated, Editable: a.Editable, File: a.File}
		if !a.Secret {
			f.Value = a.Value
		}
		out.Fields = append(out.Fields, f)
	}
	for _, d := range m.Domains {
		out.Domains = append(out.Domains, reconfigureDomain{Service: d.Service, Description: d.Description, Value: domains[d.Service]})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleApplyTemplateReconfigure handles POST /api/v1/apps/{name}/template-reconfigure; dry_run only answers the diff.
func (rt *Router) handleApplyTemplateReconfigure(w http.ResponseWriter, r *http.Request) {
	var req reconfigureRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	appID := r.PathValue("name")
	if msg := rt.templateEnvRefusal(r.Context(), req.Env); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if !req.DryRun {
		if _, ok := rt.freezeGate(w, r, appID, freezeOverride{}); !ok {
			return
		}
	}
	mu := composeGitLock(appID)
	mu.Lock()
	defer mu.Unlock()
	rev, m, ok := rt.loadReconfigure(w, r, appID)
	if !ok {
		return
	}
	if req.Revision != 0 && req.Revision != rev.Revision {
		writeError(w, http.StatusConflict, "the compose file changed since you opened the form, reload it")
		return
	}
	if err := m.CheckFileInputs(req.Env, rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyTemplatesFileInputMaxBytes)); err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
		return
	}
	body, changes, kept, err := m.Reconfigure([]byte(rev.Compose), req.Env, req.Domains)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	out := reconfigureResult{AppID: appID, Changes: []reconfigureChange{}, Kept: kept}
	for _, c := range changes {
		if c.Secret {
			c.From, c.To = reconfigureMask, reconfigureMask
		}
		out.Changes = append(out.Changes, reconfigureChange{Key: c.Key, Path: c.Path, From: c.From, To: c.To})
	}
	if req.DryRun || len(changes) == 0 {
		writeJSON(w, http.StatusOK, out)
		return
	}
	grants, ok := rt.rollbackCapGrants(w, r, appID, rev.TemplateID)
	if !ok {
		return
	}
	saved, err := rt.loadComposeVariables(r.Context(), appID, rev.Revision)
	if err != nil {
		rt.internalError(w, "api: template reconfigure: load variables failed", err, slog.String("app", appID))
		return
	}
	var added []string
	// Source "api" keeps the template upgrade baseline on the original install.
	resp, ok := rt.deployComposeBody(w, r, appID, body, composeDeployOpts{
		profiles: rev.Profiles, source: store.ComposeRevisionSourceAPI, templateID: rev.TemplateID, saved: saved,
		capGrants: grants, dropUngrantedCaps: true, addedCaps: &added,
	})
	if !ok {
		return
	}
	rt.auditAddedCapabilities(r, appID, rev.TemplateID, "template_reconfigure", added)
	out.Applied, out.Deploy = true, resp
	writeJSON(w, http.StatusOK, out)
}
