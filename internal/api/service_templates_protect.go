package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

const (
	protectKindVolume          = "volume"
	protectKindComposeDatabase = "compose_database"
	protectKindDatabase        = "database"
	protectKindHostDirectory   = "host_directory"

	protectStatusPlanned    = "planned"
	protectStatusCreated    = "created"
	protectStatusGap        = "gap"
	protectStatusDenied     = "denied"
	protectStatusFailed     = "failed"
	protectStatusNotCovered = "not_covered"
	// A held call must not read as failed, or clients retry and pile up approval requests.
	protectStatusPendingApproval = "pending_approval"

	protectReasonPendingApproval = "waiting for approval; approve or reject it instead of retrying"

	protectLocationRemote       = "remote"
	protectLocationControlPlane = "control_plane_host"
	protectLocationNode         = "node_disk"
)

type templateProtectRequest struct {
	// TargetID is optional: the auto protect target, or the only configured target, is used when empty.
	TargetID   string `json:"target_id,omitempty"`
	Schedule   string `json:"schedule,omitempty"`
	Retain     int    `json:"retain,omitempty"`
	RetainDays int    `json:"retain_days,omitempty"`
}

type templateProtectTarget struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Location string `json:"location"`
	Warning  string `json:"warning,omitempty"`
}

type templateProtectItem struct {
	Kind string `json:"kind"`
	// App is the service name for a volume and the stack name for a database dump.
	App    string `json:"app"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	Note   string `json:"note,omitempty"`
	// ApprovalID names the request holding a pending_approval item.
	ApprovalID string `json:"approval_id,omitempty"`
}

type templateProtectReport struct {
	Target     *templateProtectTarget `json:"target,omitempty"`
	TargetGap  string                 `json:"target_gap,omitempty"`
	Schedule   string                 `json:"schedule"`
	Retain     int                    `json:"retain"`
	RetainDays int                    `json:"retain_days"`
	Items      []templateProtectItem  `json:"items"`
	// AutoProtectActive reports a standing policy that may schedule new volumes on its own.
	AutoProtectActive bool     `json:"auto_protect_active"`
	Notes             []string `json:"notes,omitempty"`
}

type templateInstallResponse struct {
	composeDeployResponse
	Protection *templateProtectReport `json:"protection,omitempty"`
	// ManagedDatabase names the managed database created for this install.
	ManagedDatabase string `json:"managed_database,omitempty"`
	// HostWarnings lists unmet host requirements on the local node; the install still went ahead.
	HostWarnings []string `json:"host_warnings,omitempty"`
}

type templateInstallPlanResponse struct {
	Name       string                `json:"name"`
	Services   []string              `json:"services"`
	Protection templateProtectReport `json:"protection"`
	// ManagedDatabase names the managed database an install would create.
	ManagedDatabase string `json:"managed_database,omitempty"`
}

type templatePlanKey struct{}

// handlePlanServiceTemplateInstall handles POST /api/v1/service-templates/{id}/install/plan.
// A separate route, so a client asking for a dry run can never install by accident.
func (rt *Router) handlePlanServiceTemplateInstall(w http.ResponseWriter, r *http.Request) {
	// ref: ebd7e1a14101
	rt.installServiceTemplate(w, r.WithContext(context.WithValue(r.Context(), templatePlanKey{}, true)))
}

func isTemplatePlan(r *http.Request) bool {
	v, _ := r.Context().Value(templatePlanKey{}).(bool)
	return v
}

// normalizeProtectRequest fills bounded defaults and rejects bad input before anything is deployed.
func normalizeProtectRequest(p templateProtectRequest) (templateProtectRequest, error) {
	d := currentBackupDefaults()
	if p.Schedule == "" {
		p.Schedule = d.Schedule
	}
	if p.Retain < 0 || p.RetainDays < 0 {
		return p, errors.New("protect.retain and protect.retain_days must not be negative")
	}
	if p.Retain == 0 {
		p.Retain = d.Retain
	}
	if p.Retain <= 0 {
		p.Retain = fallbackBackupRetain
	}
	if p.RetainDays == 0 {
		p.RetainDays = d.RetainDays
	}
	if p.RetainDays <= 0 {
		p.RetainDays = fallbackBackupDays
	}
	if err := cronexpr.Validate(p.Schedule, time.UTC, time.Now()); err != nil {
		return p, fmt.Errorf("invalid protect.schedule: %w", err)
	}
	return p, nil
}

// protectItems lists everything the stack keeps on disk that a schedule can or cannot cover.
func protectItems(app string, services []store.DesiredService) []templateProtectItem {
	items := []templateProtectItem{}
	for _, svc := range services {
		key := strings.TrimPrefix(svc.Name, app+"-")
		_, isDB := backup.ComposeServiceEngine(svc.Image)
		if isDB {
			items = append(items, templateProtectItem{Kind: protectKindComposeDatabase, App: app, Name: key})
		}
		for _, v := range toAppVolumeResources(svc) {
			it := templateProtectItem{Kind: protectKindVolume, App: svc.Name, Name: v.Name}
			if isDB {
				it.Note = "file copy of a running database; prefer the database dump for restores"
			} else if _, ok := catalog.BackupRecipeFor(svc.TemplateID, v.Name); ok {
				it.Note = "a backup recipe is available; review it in the volume's backup policy"
			}
			items = append(items, it)
		}
		for _, m := range svc.BindMounts {
			items = append(items, templateProtectItem{Kind: protectKindHostDirectory, App: svc.Name, Name: m.ContainerPath, Status: protectStatusNotCovered, Reason: "host directory mounts are not backed up by a schedule"})
		}
	}
	return items
}

// plannedServices translates a rendered template the way a deploy would, saving and generating nothing.
func plannedServices(app string, body []byte, interpEnv map[string]string, capGrants map[string][]string) ([]store.DesiredService, error) {
	file, err := compose.Parse(body)
	if err != nil {
		return nil, err
	}
	file.CapGrants, file.DropUngrantedCaps = capGrants, true
	if _, err := file.ApplyProfiles(nil); err != nil {
		return nil, err
	}
	file.InterpVars = map[string]string{}
	for k, v := range interpEnv {
		file.InterpVars[k] = v
	}
	placeholder := func(string, string, int) (string, error) { return "planned", nil }
	discard := func(string, string, string) error { return nil }
	if _, _, err := compose.ResolveMagicVars(file, placeholder, discard); err != nil {
		return nil, err
	}
	services, _, err := compose.ToDesiredServices(app, file)
	return services, err
}

// callAsCaller runs one REST call through the full handler chain with the caller's own credentials,
// so abilities, resource policies, agent limits and audit apply exactly as for a direct request.
func (rt *Router) callAsCaller(r *http.Request, method, path string, body any) (int, []byte, error) {
	rt.iac.once.Do(func() { rt.iac.h = rt.Handler() })
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, fmt.Errorf("api: template protect: encode request: %w", err)
		}
		rdr = bytes.NewReader(raw)
	}
	// The app is already installed, so a dropped connection must not leave protection half applied.
	req, err := http.NewRequestWithContext(context.WithoutCancel(r.Context()), method, path, rdr)
	if err != nil {
		return 0, nil, fmt.Errorf("api: template protect: build request: %w", err)
	}
	req.Header = r.Header.Clone()
	req.Header.Del("Content-Length")
	// The reply is decoded here, so it must not come back compressed.
	req.Header.Del("Accept-Encoding")
	req.Header.Del("Idempotency-Key")
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr, req.Host, req.TLS = r.RemoteAddr, r.Host, r.TLS
	rec := &bufferedResponse{header: http.Header{}, status: http.StatusOK}
	rt.iac.h.ServeHTTP(rec, req)
	return rec.status, rec.body.Bytes(), nil
}

// resolveProtectTarget picks a target from the list the caller itself may see.
func (rt *Router) resolveProtectTarget(r *http.Request, wanted string) (*templateProtectTarget, string) {
	status, body, err := rt.callAsCaller(r, http.MethodGet, "/api/v1/backup-targets", nil)
	if err != nil || status != http.StatusOK {
		if err != nil {
			rt.logger.Warn("api: template protect: list targets failed", slog.String("error", err.Error()))
		}
		return nil, "backup targets could not be listed with your access"
	}
	var targets []backupTargetResource
	if err := json.Unmarshal(body, &targets); err != nil {
		rt.logger.Warn("api: template protect: decode targets failed", slog.String("error", err.Error()))
		return nil, "backup targets could not be listed with your access"
	}
	if len(targets) == 0 {
		return nil, "no backup target is configured; add one, then schedule these backups"
	}
	if wanted == "" && rt.runtimeSettings != nil {
		auto := rt.runtimeSettings.String(r.Context(), runtimesettings.KeyBackupAutoProtectTarget)
		for _, t := range targets {
			if auto != "" && t.ID == auto {
				wanted = auto
			}
		}
	}
	if wanted == "" {
		if len(targets) > 1 {
			return nil, "several backup targets exist; choose one with protect.target_id"
		}
		wanted = targets[0].ID
	}
	for _, t := range targets {
		if t.ID == wanted {
			return describeProtectTarget(t), ""
		}
	}
	return nil, "backup target not found"
}

func describeProtectTarget(t backupTargetResource) *templateProtectTarget {
	out := &templateProtectTarget{ID: t.ID, Name: t.Name, Provider: t.Provider, Location: protectLocationRemote}
	switch {
	case t.Provider == backupProviderLocal:
		out.Location = protectLocationControlPlane
		out.Warning = "local storage only: backups stay on the control plane host and are lost with that host"
	case strings.HasPrefix(t.Endpoint, store.AgentEndpointScheme):
		out.Location = protectLocationNode
		out.Warning = "backups stay on one node's disk and are lost with that node, including when it also runs this app"
	}
	return out
}

func (rt *Router) newProtectReport(r *http.Request, p templateProtectRequest, items []templateProtectItem) templateProtectReport {
	rep := templateProtectReport{Schedule: p.Schedule, Retain: p.Retain, RetainDays: p.RetainDays, Items: items}
	rep.Target, rep.TargetGap = rt.resolveProtectTarget(r, p.TargetID)
	_, rep.AutoProtectActive = rt.autoProtectPolicy(r.Context())
	if len(items) == 0 {
		rep.Notes = append(rep.Notes, "this template declares no volumes or databases, so there is nothing to back up")
	}
	for i := range rep.Items {
		if rep.Items[i].Status == "" && rep.Target == nil {
			rep.Items[i].Status, rep.Items[i].Reason = protectStatusGap, rep.TargetGap
		}
	}
	return rep
}

// predictProtectDenial answers for a resource that does not exist yet; the real schedule call decides on apply.
func (rt *Router) predictProtectDenial(r *http.Request, allowed func(resourceRef) (bool, error), app string) (string, error) {
	return rt.predictCallDenial(r, allowed, appRef(app), "scheduling backups needs the "+AbilityWriteSensitive+" ability on this app", agentRequest{
		Ability: AbilityWriteSensitive, Method: http.MethodPut,
		Path:    "/api/v1/apps/" + app + "/volumes/data/backup-schedule",
		Pattern: "PUT /api/v1/apps/{name}/volumes/{volume}/backup-schedule", ResourceKind: "app", ResourceName: app,
	})
}

// withDatabaseItem adds the managed database's own backup schedule to the stack's items.
func withDatabaseItem(items []templateProtectItem, database string) []templateProtectItem {
	if database == "" {
		return items
	}
	return append(items, templateProtectItem{Kind: protectKindDatabase, App: database, Name: database})
}

func (rt *Router) predictDatabaseProtectDenial(r *http.Request, allowed func(resourceRef) (bool, error), name string) (string, error) {
	return rt.predictCallDenial(r, allowed, databaseRef(name), "scheduling backups needs the "+AbilityWriteSensitive+" ability on this database", agentRequest{
		Ability: AbilityWriteSensitive, Method: http.MethodPut,
		Path:    "/api/v1/databases/" + name + "/backup-schedule",
		Pattern: "PUT /api/v1/databases/{name}/backup-schedule", ResourceKind: "database", ResourceName: name,
	})
}

// predictCallDenial previews whether a write:sensitive call on one resource would be refused for this caller.
func (rt *Router) predictCallDenial(r *http.Request, allowed func(resourceRef) (bool, error), ref resourceRef, denied string, req agentRequest) (string, error) {
	ok, err := allowed(ref)
	if err != nil {
		return "", err
	}
	if !ok {
		return denied, nil
	}
	rec, isToken := r.Context().Value(tokenIdentityKey{}).(*store.APIToken)
	if !isToken || rec.AgentName == "" || rt.aiControl == nil {
		return "", nil
	}
	if !hasAbility(rec.Abilities, AbilityWriteSensitive) {
		return "this agent token lacks the " + AbilityWriteSensitive + " ability", nil
	}
	s, err := rt.aiControlSettings(r.Context())
	if err != nil {
		return "", err
	}
	kindOf := func(k, n string) (string, error) { return rt.agentEnvironmentKind(r.Context(), k, n) }
	okAgent, reason, err := evaluateAgentAccess(s, experimental.Enabled(experimental.AIControl), req, kindOf)
	if err != nil || okAgent {
		return "", err
	}
	return reason, nil
}

// planTemplateProtection is the dry run: it lists what an install with protect would schedule.
func (rt *Router) planTemplateProtection(w http.ResponseWriter, r *http.Request, p templateProtectRequest, name string, tpl catalog.Template, body []byte, interpEnv map[string]string, capGrants map[string][]string, database string) {
	services, err := plannedServices(name, body, interpEnv, capGrants)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	for i := range services {
		services[i].TemplateID = tpl.ID
	}
	rep := rt.newProtectReport(r, p, withDatabaseItem(protectItems(name, services), database))
	allowed, err := rt.authorizeRefPredicate(r, AbilityWriteSensitive)
	if err != nil {
		rt.internalError(w, "api: template protect plan: authorize", err, slog.String("template", tpl.ID))
		return
	}
	for i := range rep.Items {
		it := &rep.Items[i]
		if it.Status == protectStatusNotCovered {
			continue
		}
		var reason string
		var err error
		if it.Kind == protectKindDatabase {
			reason, err = rt.predictDatabaseProtectDenial(r, allowed, it.Name)
		} else {
			reason, err = rt.predictProtectDenial(r, allowed, it.App)
		}
		if err != nil {
			rt.internalError(w, "api: template protect plan: authorize", err, slog.String("template", tpl.ID))
			return
		}
		switch {
		case reason != "":
			it.Status, it.Reason = protectStatusDenied, reason
		case it.Status == "":
			it.Status = protectStatusPlanned
		}
	}
	names := make([]string, 0, len(services))
	for _, s := range services {
		names = append(names, s.Name)
	}
	writeJSON(w, http.StatusOK, templateInstallPlanResponse{Name: name, Services: names, Protection: rep, ManagedDatabase: database})
}

// applyTemplateProtection schedules backups for the installed stack. Each item stands alone and
// a failure never touches the running app.
func (rt *Router) applyTemplateProtection(r *http.Request, p templateProtectRequest, app, database string) *templateProtectReport {
	services, err := rt.appGroups.ListServicesByApp(r.Context(), app)
	if err != nil {
		rt.logger.Error("api: template protect: list services failed", slog.String("app", app), slog.String("error", err.Error()))
		return &templateProtectReport{Schedule: p.Schedule, Retain: p.Retain, RetainDays: p.RetainDays, Items: []templateProtectItem{}, Notes: []string{"the app is installed, but its resources could not be read, so no backups were scheduled"}}
	}
	rep := rt.newProtectReport(r, p, withDatabaseItem(protectItems(app, services), database))
	for i := range rep.Items {
		it := &rep.Items[i]
		if it.Status != "" {
			continue
		}
		it.Status, it.Reason, it.ApprovalID = rt.scheduleProtectItem(r, *it, rep.Target.ID, p)
	}
	return &rep
}

func (rt *Router) scheduleProtectItem(r *http.Request, it templateProtectItem, targetID string, p templateProtectRequest) (status, reason, approvalID string) {
	base := "/api/v1/apps/" + url.PathEscape(it.App)
	path := base + "/volumes/" + url.PathEscape(it.Name) + "/backup-schedule"
	if it.Kind == protectKindComposeDatabase {
		path = base + "/compose-db-services/" + url.PathEscape(it.Name) + "/backup-schedule"
	}
	if it.Kind == protectKindDatabase {
		path = "/api/v1/databases/" + url.PathEscape(it.Name) + "/backup-schedule"
	}
	code, body, err := rt.callAsCaller(r, http.MethodPut, path, setVolumeBackupScheduleRequest{TargetID: targetID, Schedule: p.Schedule, Retain: p.Retain, RetainDays: p.RetainDays})
	if err != nil {
		rt.logger.Error("api: template protect: schedule call failed", slog.String("app", it.App), slog.String("name", it.Name), slog.String("error", err.Error()))
		return protectStatusFailed, "could not schedule this backup", ""
	}
	return protectOutcome(code, body)
}

// protectOutcome maps a schedule call's response to an item status.
func protectOutcome(code int, body []byte) (status, reason, approvalID string) {
	switch code {
	case http.StatusOK:
		return protectStatusCreated, "", ""
	case http.StatusAccepted:
		return protectStatusPendingApproval, protectReasonPendingApproval, heldApprovalID(body)
	case http.StatusForbidden:
		return protectStatusDenied, errorMessage(body, code), ""
	}
	return protectStatusFailed, errorMessage(body, code), ""
}

// heldApprovalID reads the id from either 202 shape; empty when the body names none.
func heldApprovalID(body []byte) string {
	var held struct {
		ApprovalID      string `json:"approval_id"`
		PendingApproval *struct {
			ID string `json:"id"`
		} `json:"pending_approval"`
	}
	if err := json.Unmarshal(body, &held); err != nil {
		return ""
	}
	if held.PendingApproval != nil {
		return held.PendingApproval.ID
	}
	return held.ApprovalID
}
