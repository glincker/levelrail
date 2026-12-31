package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/hostswap"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// installAppName bounds an installed stack's name: it prefixes every
// container, volume and network name the stack owns.
var installAppName = lazyre.New(`^[a-z][a-z0-9-]{0,39}$`)

type templateInstallRequest struct {
	Name    string            `json:"name,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Domains map[string]string `json:"domains,omitempty"`
	// ProjectID groups the installed services under a project; empty uses the switcher's project.
	ProjectID string `json:"project_id,omitempty"`
	// AllowPlatformMismatch installs despite an architecture the template did not verify.
	AllowPlatformMismatch bool `json:"allow_platform_mismatch,omitempty"`
	// NodeID pins the install to one node (id or name); NodeSelector takes the least loaded node matching key=value labels.
	NodeID       string `json:"node_id,omitempty"`
	NodeSelector string `json:"node_selector,omitempty"`
	// Protect schedules backups for the stack's volumes and databases once it is installed.
	Protect *templateProtectRequest `json:"protect,omitempty"`
	// ManagedDatabase replaces the template's bundled database with a managed one.
	ManagedDatabase bool `json:"managed_database,omitempty"`
	// DatabaseName names the managed database; derived from the app name when empty.
	DatabaseName string `json:"database_name,omitempty"`
	// ExistingDatabase replaces the bundled database with a new login and database on a managed one.
	ExistingDatabase string `json:"existing_database,omitempty"`
	// Mail sends the template's mail through a connected provider. It needs a root account.
	Mail *templateMailRequest `json:"mail,omitempty"`
	// HoldSetup keeps the app behind the built-in sign-in until its setup is done. When it is
	// left out, only a template whose first visitor becomes the administrator is held.
	HoldSetup *bool `json:"hold_setup,omitempty"`
}

func manifestIcon(m *catalog.Manifest) string {
	if m == nil {
		return ""
	}
	return m.Icon
}

// handleInstallServiceTemplate handles POST /api/v1/service-templates/{id}/install:
// renders a manifest template with the operator's prompt values and
// domains, then deploys it as a compose app through deployComposeBody.
// Unlike .../deploy it is not a trial and it accepts configuration.
func (rt *Router) handleInstallServiceTemplate(w http.ResponseWriter, r *http.Request) {
	rec := &compatRecorder{ResponseWriter: w}
	rt.installServiceTemplate(rec, r)
	rt.recordTemplateCompat(r, r.PathValue("id"), rec)
}

func (rt *Router) installServiceTemplate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if strings.Contains(id, "/") {
		rt.installSourceTemplate(w, r, id)
		return
	}
	tpl, ok := catalog.TemplateByID(id)
	if !ok || !templateAvailable(id) {
		writeError(w, http.StatusNotFound, "service template not found")
		return
	}
	rt.installTemplate(w, r, tpl)
}

// installTemplate is the one install path for built-in and source templates, so
// the compose guard, platform preflight and capability grants cannot differ.
func (rt *Router) installTemplate(w http.ResponseWriter, r *http.Request, tpl catalog.Template) {
	noManifest := "template " + strconv.Quote(tpl.ID) + " has no install manifest (it declares no env, domain or database settings), so it cannot be configured at install time; use 'templates deploy " + tpl.ID + "' (POST /api/v1/service-templates/" + tpl.ID + "/deploy) instead"
	binding, bound := catalog.DatabaseBindingFor(tpl.ID)
	if tpl.Manifest == nil && !bound {
		writeError(w, http.StatusConflict, noManifest)
		return
	}
	var req templateInstallRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	switch {
	case req.ExistingDatabase != "" && (req.ManagedDatabase || !bound):
		writeError(w, http.StatusBadRequest, "existing_database needs a template with a database, and cannot be combined with managed_database")
		return
	case tpl.Manifest == nil && !req.ManagedDatabase && req.ExistingDatabase == "":
		writeError(w, http.StatusConflict, noManifest)
		return
	case req.ManagedDatabase && !bound:
		writeError(w, http.StatusBadRequest, "this template cannot use a managed database")
		return
	case !req.ManagedDatabase && req.DatabaseName != "":
		writeError(w, http.StatusBadRequest, "database_name needs managed_database")
		return
	case tpl.Manifest == nil && (len(req.Env) > 0 || len(req.Domains) > 0):
		writeError(w, http.StatusBadRequest, "this template takes no env or domains at install; set them on the app afterwards")
		return
	}
	plan := isTemplatePlan(r)
	if plan && req.Protect == nil {
		req.Protect = &templateProtectRequest{}
	}
	if req.Protect != nil {
		p, err := normalizeProtectRequest(*req.Protect)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		req.Protect = &p
	}
	if rec, ok := w.(*compatRecorder); ok {
		rec.callerName = req.Name
	}
	name := req.Name
	if name == "" {
		generated, err := rt.generateOneClickAppName(r.Context(), strings.ReplaceAll(tpl.ID, "/", "-"))
		if err != nil {
			rt.internalError(w, "api: install template: generate app name failed", err, slog.String("template", tpl.ID))
			return
		}
		name = generated
	}
	if !installAppName.MatchString(name) {
		writeError(w, http.StatusBadRequest, "name must start with a letter and use only lowercase letters, digits and dashes (40 characters at most)")
		return
	}
	target, ok := rt.resolveRequestNode(w, r, req.NodeID, req.NodeSelector)
	if !ok {
		return
	}
	if reason, overridable := rt.platformPreflightOn(r.Context(), tpl, target, rt.portHolderVisible(r)); reason != "" && (!overridable || !req.AllowPlatformMismatch) {
		writeError(w, http.StatusUnprocessableEntity, reason)
		return
	}
	if rt.refuseIfTeardownPending(w, r, name) {
		return
	}
	req.ProjectID = defaultProjectFor(r, req.ProjectID)
	if err := rt.authorizeProjectRef(r, AbilityDeploy, req.ProjectID); err != nil {
		if errors.Is(err, store.ErrProjectNotFound) {
			writeError(w, http.StatusBadRequest, "unknown project_id")
			return
		}
		rt.internalError(w, "api: install template: check project failed", err, slog.String("project_id", req.ProjectID))
		return
	}
	if _, err := rt.appCompose.GetAppByName(r.Context(), name); err == nil {
		writeError(w, http.StatusConflict, "an app named "+name+" already exists")
		return
	} else if !errors.Is(err, store.ErrAppNotFound) {
		rt.internalError(w, "api: install template: check name failed", err, slog.String("name", name))
		return
	}
	if !rt.refuseDeniedNewName(w, r, name) {
		return
	}
	if msg := rt.templateEnvRefusal(r.Context(), req.Env); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	setup, ok := rt.planTemplateSetup(w, r, name, catalog.AccessFor(tpl), catalog.MailFor(tpl), req.HoldSetup, req.Mail)
	if !ok {
		return
	}
	body, grants, interpEnv, ok := rt.renderTemplateInstall(w, r, tpl, req)
	if !ok {
		return
	}
	var dbName string
	var links map[string]map[string]store.DatabaseEnvRef
	if req.ManagedDatabase {
		var err error
		if dbName, err = managedDatabaseName(name, req.DatabaseName); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if body, err = binding.Strip(body, true); err != nil {
			rt.internalError(w, "api: install template: apply database binding failed", err, slog.String("template", tpl.ID))
			return
		}
		if !rt.managedDatabaseFree(w, r, dbName) {
			return
		}
		links = managedDatabaseLinks(binding, dbName)
	}
	var existing *store.DesiredDatabase
	if req.ExistingDatabase != "" {
		var nodeID string
		if target != nil {
			nodeID = target.id
		}
		if existing, ok = rt.existingBindTarget(w, r, binding, req.ExistingDatabase, nodeID); !ok {
			return
		}
	}
	if plan {
		if existing != nil {
			var err error
			if body, err = binding.Strip(body, true); err != nil {
				rt.internalError(w, "api: install template: apply database binding failed", err, slog.String("template", tpl.ID))
				return
			}
		}
		rt.planTemplateProtection(w, r, *req.Protect, name, tpl, body, interpEnv, catalog.CapGrantMap(grants), dbName)
		return
	}
	r = r.WithContext(store.WithDomainClaimProject(r.Context(), req.ProjectID))
	if dbName != "" {
		create := managedDatabaseCreate{Name: dbName, Engine: binding.Engine, Version: binding.Version, ProjectID: req.ProjectID}
		if target != nil {
			create.NodeID = target.id
		}
		if !rt.createManagedDatabase(w, r, create) {
			return
		}
	}
	var undoExisting func()
	if existing != nil {
		if body, undoExisting, ok = rt.bindExistingDatabase(w, r, name, binding, existing, body); !ok {
			return
		}
	}
	deployW, failed := w, &deployErrorBuffer{header: http.Header{}}
	if dbName != "" {
		deployW = failed
	}
	resp, ok := rt.lockedComposeDeploy(deployW, r, name, body, composeDeployOpts{source: store.ComposeRevisionSourceTemplate, templateID: tpl.ID, projectID: req.ProjectID, interpEnv: interpEnv, capGrants: catalog.CapGrantMap(grants), node: target, databaseLinks: links, setup: setup})
	if !ok {
		if dbName != "" {
			rt.failManagedInstall(w, r, failed, dbName)
		}
		if undoExisting != nil {
			undoExisting()
		}
		return
	}
	if existing != nil {
		resp.Notices = append(resp.Notices, composeNoticeResult{Level: string(compose.NoticeLevelWarning), Message: "The app has its own database on " + existing.Name + ". Check that the backups of " + existing.Name + " include it."})
	}
	if n, ok := rt.lowMemoryNotice(tpl.RecommendedMemoryBytes); ok {
		resp.Notices = append(resp.Notices, n)
	}
	if req.ProjectID != "" {
		for _, svc := range resp.Services {
			if err := rt.apps.UpdateServiceProject(r.Context(), svc.Name, req.ProjectID); err != nil {
				rt.logger.Error("api: install template: assign project failed", slog.String("error", err.Error()), slog.String("name", svc.Name), slog.String("project_id", req.ProjectID))
				w.Header().Set("X-Project-Incomplete", "true")
			}
		}
	}
	if tpl.Manifest != nil && !rt.auditCapabilityGrants(r, name, tpl.Manifest, grants) {
		w.Header().Set("X-Audit-Incomplete", "true")
	}
	for _, g := range grants {
		if isLogsGrant(g) && rt.multiTeam(r.Context()) {
			resp.Notices = append(resp.Notices, composeNoticeResult{Level: string(compose.NoticeLevelWarning), Message: logsGrantExposureNotice})
			break
		}
	}
	out := templateInstallResponse{composeDeployResponse: resp, ManagedDatabase: dbName}
	if target == nil || target.id == "" {
		out.HostWarnings = hostRequirementWarnings(tpl)
	}
	if req.Protect != nil {
		out.Protection = rt.applyTemplateProtection(r, *req.Protect, name, dbName)
	}
	writeJSON(w, http.StatusOK, out)
}

// renderTemplateInstall returns the compose body to deploy; a template without a manifest is used as written.
func (rt *Router) renderTemplateInstall(w http.ResponseWriter, r *http.Request, tpl catalog.Template, req templateInstallRequest) ([]byte, []catalog.CapabilityGrant, map[string]string, bool) {
	if tpl.Manifest == nil {
		return []byte(tpl.Compose), nil, nil, true
	}
	if err := tpl.Manifest.CheckFileInputs(req.Env, rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyTemplatesFileInputMaxBytes)); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return nil, nil, nil, false
	}
	body, err := tpl.Manifest.Render(catalog.InstallInput{Env: req.Env, Domains: req.Domains}, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return nil, nil, nil, false
	}
	grants, ok := rt.resolveTemplateCapabilities(w, r, tpl.Manifest)
	if !ok {
		return nil, nil, nil, false
	}
	return []byte(body), grants, interpEnvWithoutFiles(tpl.Manifest, req.Env), true
}

// interpEnvWithoutFiles drops file bodies from the install env so a config file
// is never kept as an app env var.
func interpEnvWithoutFiles(m *catalog.Manifest, env map[string]string) map[string]string {
	out := make(map[string]string, len(env))
	for k, v := range env {
		out[k] = v
	}
	for _, k := range m.FileInputKeys() {
		delete(out, k)
	}
	return out
}

// lowMemoryNotice is a plain warning, never a block, when a template wants more
// RAM than the host has free.
func (rt *Router) lowMemoryNotice(recommended int64) (composeNoticeResult, bool) {
	if recommended <= 0 {
		return composeNoticeResult{}, false
	}
	read := rt.doctorHostMemory
	if read == nil {
		read = func() (int64, int64, error) { return telemetry.HostMemoryBytes() }
	}
	_, avail, err := read()
	if err != nil || avail <= 0 || avail >= recommended {
		return composeNoticeResult{}, false
	}
	msg := fmt.Sprintf("This template recommends %s of memory and this host has %s free.", humanBytes(recommended), humanBytes(avail))
	if hostswap.Read("").SwapBytes == 0 {
		msg += " No swap is configured: open Settings, Doctor (/settings/system-status) and press Fix on the Swap check (it shows the size and undo steps first)."
	}
	return composeNoticeResult{Level: string(compose.NoticeLevelWarning), Message: msg}, true
}
