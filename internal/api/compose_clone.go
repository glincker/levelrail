package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type composeCloneRequest struct {
	NewName      string `json:"new_name"`
	Domains      string `json:"domains,omitempty"`
	DomainSuffix string `json:"domain_suffix,omitempty"`
	// CopySecrets carries variables, secret values and generated passwords; needs read:sensitive.
	CopySecrets bool `json:"copy_secrets,omitempty"`
	// CopyData copies volume data on the source's node; needs write:sensitive.
	CopyData bool `json:"copy_data,omitempty"`
	// RelinkDatabases connects the copy to the same databases; needs read:sensitive and database write.
	RelinkDatabases bool              `json:"relink_databases,omitempty"`
	Variables       map[string]string `json:"variables,omitempty"`
}

type composeClonePlanResponse struct {
	AppID    string `json:"app_id"`
	NewName  string `json:"new_name"`
	Revision int    `json:"revision"`
	compose.ClonePlan
	// Variables are the ${VAR} names the source holds values for, never the values.
	Variables     []string            `json:"variables,omitempty"`
	DatabaseLinks []stackDatabaseLink `json:"database_links,omitempty"`
}

func (rt *Router) registerComposeCloneRoutes(mux *http.ServeMux) {
	// ref: 991d50b00de0
	// Previews cloning a stack without writing anything.
	mux.HandleFunc("GET /api/v1/apps/{name}/compose/clone/preview", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handlePreviewComposeClone))
	// Clones a stack under a new name through the normal deploy gates.
	mux.HandleFunc("POST /api/v1/apps/{name}/compose/clone", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleCloneComposeStack))
}

type composeCloneSource struct {
	rev     store.ComposeRevision
	members []store.DesiredService
	domain  func(string) string
	plan    compose.ClonePlan
}

// loadComposeClone validates the request and plans it; it writes its own error on false.
func (rt *Router) loadComposeClone(w http.ResponseWriter, r *http.Request, appID string, req composeCloneRequest) (composeCloneSource, bool) {
	var out composeCloneSource
	if err := spec.ValidateNewAppName(req.NewName); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return out, false
	}
	opts, err := cloneDomainsFor(cloneAppRequest{Domains: req.Domains, DomainSuffix: req.DomainSuffix})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return out, false
	}
	out.domain = func(d string) string {
		if next := deriveCloneDomains([]string{d}, opts); len(next) == 1 {
			return next[0]
		}
		return ""
	}
	var ok bool
	if out.rev, out.members, ok = rt.latestComposeRevision(w, r, appID); !ok {
		return out, false
	}
	out.plan, err = compose.PlanClone([]byte(out.rev.Compose), appID, req.NewName, out.rev.Profiles, out.domain)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return out, false
	}
	if taken, err := rt.composeCloneNameTaken(r.Context(), req.NewName); err != nil {
		rt.internalError(w, "api: compose clone: check new name failed", err, slog.String("new_name", req.NewName))
		return out, false
	} else if taken {
		out.plan.Blockers = append(out.plan.Blockers, "the name "+req.NewName+" is already in use")
	}
	for _, m := range out.members {
		if !req.RelinkDatabases && (len(m.DatabaseEnv) > 0 || m.DatabaseAttachment != nil) {
			out.plan.Warnings = append(out.plan.Warnings, m.Name+": managed database connections are not carried over")
		}
	}
	if rt.composeGitManaged(r.Context(), appID) {
		out.plan.Warnings = append(out.plan.Warnings, "the copy is not connected to the git repository")
	}
	if req.CopyData {
		if out.plan.GeneratedSecrets && !req.CopySecrets {
			out.plan.Blockers = append(out.plan.Blockers, "copied data needs the same generated passwords: turn on copy secrets")
		}
		out.plan.Warnings = append(out.plan.Warnings, "volumes are copied while the source runs, stop it first for a consistent database copy")
	}
	return out, true
}

func (rt *Router) composeCloneNameTaken(ctx context.Context, name string) (bool, error) {
	if err := rt.appNameFree(ctx, name); errors.Is(err, errAppNameTaken) {
		return true, nil
	} else if err != nil {
		return false, err
	}
	if _, err := rt.apps.GetDesiredService(ctx, name); err == nil {
		return true, nil
	} else if !errors.Is(err, store.ErrServiceNotFound) {
		return false, fmt.Errorf("load %q: %w", name, err)
	}
	return rt.stackNameTaken(ctx, name)
}

// handlePreviewComposeClone handles GET /api/v1/apps/{name}/compose/clone/preview; it writes nothing.
func (rt *Router) handlePreviewComposeClone(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	req := composeCloneRequest{
		NewName: q.Get("new_name"), Domains: q.Get("domains"), DomainSuffix: q.Get("domain_suffix"),
		CopySecrets: q.Get("copy_secrets") == "true", CopyData: q.Get("copy_data") == "true",
		RelinkDatabases: q.Get("relink_databases") == "true",
	}
	appID := r.PathValue("name")
	src, ok := rt.loadComposeClone(w, r, appID, req)
	if !ok {
		return
	}
	vars, err := rt.loadComposeVariables(r.Context(), appID, src.rev.Revision)
	if err != nil {
		rt.internalError(w, "api: compose clone: load variables failed", err, slog.String("app", appID))
		return
	}
	src.plan.Warnings = append(src.plan.Warnings, rt.composeCloneCarryNotes(r.Context(), appID, src, req.CopySecrets)...)
	writeJSON(w, http.StatusOK, composeClonePlanResponse{
		AppID: appID, NewName: req.NewName, Revision: src.rev.Revision, ClonePlan: src.plan, Variables: slices.Sorted(maps.Keys(vars)),
		DatabaseLinks: stackDatabaseLinks(appID, src.members, cloneLinkAction),
	})
}

// authorizeComposeClone checks the consents on every member, not only the stack name.
func (rt *Router) authorizeComposeClone(w http.ResponseWriter, r *http.Request, appID string, req composeCloneRequest, members []store.DesiredService) bool {
	refs := []resourceRef{appRef(appID)}
	for _, m := range members {
		refs = append(refs, appRef(m.Name))
	}
	if req.RelinkDatabases && !rt.authorizeStackRelink(w, r, members) {
		return false
	}
	if req.CopySecrets {
		if rt.secrets == nil {
			writeError(w, http.StatusNotImplemented, "secrets are not configured")
			return false
		}
		if !rt.authorizeRefs(w, r, AbilityReadSensitive, notFoundAs(http.StatusForbidden, "copying secret values requires read:sensitive on the source stack"), refs...) {
			return false
		}
		if msg := rt.cloneEnvRefusal(r.Context(), members); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return false
		}
	}
	if req.CopyData {
		for _, m := range members {
			if !rt.authorizeCloneData(w, r, m.Name, cloneAppRequest{NewName: req.NewName + strings.TrimPrefix(m.Name, appID)}) {
				return false
			}
			if rt.refuseK8sTargetLocalAction(w, r, m.Name, "copy its data") || (len(m.Volumes) > 0 && rt.refuseIfProtectedEnvironment(w, r, m.Name, hintVolumeDataProtected)) {
				return false
			}
		}
	}
	return true
}

// handleCloneComposeStack handles POST /api/v1/apps/{name}/compose/clone: the latest compose file
// deploys under the new name through every normal deploy gate.
func (rt *Router) handleCloneComposeStack(w http.ResponseWriter, r *http.Request) {
	var req composeCloneRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	appID := r.PathValue("name")
	mu := composeGitLock(req.NewName)
	mu.Lock()
	defer mu.Unlock()
	src, ok := rt.loadComposeClone(w, r, appID, req)
	if !ok {
		return
	}
	if len(src.plan.Blockers) > 0 {
		writeError(w, http.StatusConflict, strings.Join(src.plan.Blockers, "; "))
		return
	}
	if !rt.authorizeComposeClone(w, r, appID, req, src.members) {
		return
	}
	body, err := compose.RewriteDomains([]byte(src.rev.Compose), src.domain)
	if err == nil {
		// Stripped from the text, not only this deploy: the copy is deployed again from its saved file.
		body, err = compose.StripFixedNetworks(body)
	}
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	variables := map[string]string{}
	if req.CopySecrets {
		saved, err := rt.loadComposeVariables(r.Context(), appID, src.rev.Revision)
		if err != nil {
			rt.internalError(w, "api: compose clone: load variables failed", err, slog.String("app", appID))
			return
		}
		maps.Copy(variables, saved)
		if err := rt.copyComposeGeneratedSecrets(r.Context(), appID, req.NewName); err != nil {
			rt.internalError(w, "api: compose clone: copy generated secrets failed", err, slog.String("app", appID))
			return
		}
	}
	maps.Copy(variables, req.Variables)
	resp, ok := rt.deployComposeBody(w, r, req.NewName, body, composeDeployOpts{
		profiles: src.rev.Profiles, source: store.ComposeRevisionSourceAPI, templateID: src.rev.TemplateID,
		dropUngrantedCaps: src.rev.TemplateID != "", variables: variables, createOnly: true, suspended: req.CopyData,
	})
	if !ok {
		rt.dropComposeCloneSecrets(r.Context(), req.NewName)
		return
	}
	if !rt.finishComposeClone(w, r, appID, req, src) {
		return
	}
	rt.logger.Info("api: compose: cloned", slog.String("app", appID), slog.String("new_name", req.NewName), slog.Bool("data", req.CopyData))
	writeJSON(w, http.StatusCreated, map[string]any{"app_id": req.NewName, "cloned_from": appID, "deploy": resp})
}

// copyComposeGeneratedSecrets carries SERVICE_ passwords so the copy resolves the same values.
func (rt *Router) copyComposeGeneratedSecrets(ctx context.Context, from, to string) error {
	if err := errors.Join(secrets.AppNamespace(from), secrets.AppNamespace(to)); err != nil {
		return err
	}
	keys, err := rt.secrets.ListKeys(ctx, from)
	if err != nil {
		return fmt.Errorf("list secrets: %w", err)
	}
	for _, k := range keys {
		if !strings.HasPrefix(k.Key, "compose_") {
			continue
		}
		value, err := rt.secrets.Resolve(ctx, from, k.Key)
		if err != nil {
			return fmt.Errorf("resolve %q: %w", k.Key, err)
		}
		if err := rt.secrets.SetValueGuarded(ctx, to, k.Key, value, false); err != nil {
			return fmt.Errorf("copy %q: %w", k.Key, err)
		}
	}
	return nil
}

// dropComposeCloneSecrets removes what was carried for a deploy that was refused. The name was free under the lock.
func (rt *Router) dropComposeCloneSecrets(ctx context.Context, name string) {
	if rt.secrets == nil || secrets.AppNamespace(name) != nil {
		return
	}
	if members, err := rt.appGroups.ListServicesByApp(ctx, name); err != nil || len(members) > 0 {
		return
	}
	if err := rt.secrets.DeleteAll(context.WithoutCancel(ctx), name); err != nil {
		rt.logger.Error("api: compose clone: drop carried secrets failed", slog.String("error", err.Error()), slog.String("new_name", name))
	}
}

// finishComposeClone carries per-app secrets and env, then the data, and only then starts the copy.
func (rt *Router) finishComposeClone(w http.ResponseWriter, r *http.Request, appID string, req composeCloneRequest, src composeCloneSource) bool {
	ctx, members := r.Context(), src.members
	fail := func(step, service string, err error) bool {
		rt.internalError(w, "api: compose clone: "+step+" failed after the stack was created", err, slog.String("service", service))
		return false
	}
	base, err := composeBaseEnv(src.rev.Compose)
	if err != nil {
		return fail("reading the compose file", appID, err)
	}
	for _, m := range members {
		name := req.NewName + strings.TrimPrefix(m.Name, appID)
		clone, err := rt.apps.GetDesiredService(ctx, name)
		if errors.Is(err, store.ErrServiceNotFound) {
			continue
		}
		if err != nil {
			return fail("loading the copy", name, err)
		}
		if err := rt.carryComposeCloneSettings(ctx, appID, m, clone, base[strings.TrimPrefix(m.Name, appID+"-")], req.CopySecrets); err != nil {
			return fail("carrying settings", name, err)
		}
		if req.CopySecrets {
			if err := rt.applyCloneExtras(ctx, m, cloneAppRequest{NewName: name, CopySecrets: true}); err != nil {
				return fail("copying secrets", name, err)
			}
			rt.copyEnvSettings(ctx, m.Name, name)
			rt.copyVariableNotes(ctx, m.Name, name)
		}
		if req.RelinkDatabases {
			if err := rt.relinkCloneDatabases(ctx, m, name); err != nil {
				return fail("connecting databases", name, err)
			}
		}
		if req.CopyData && !rt.copyComposeCloneData(w, r, m, *clone) {
			return false
		}
	}
	if !req.CopyData {
		rt.nudgeReconciler()
		return true
	}
	for _, m := range members {
		name := req.NewName + strings.TrimPrefix(m.Name, appID)
		if err := rt.apps.UpdateServiceSuspended(ctx, name, m.Suspended); err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			return fail("starting", name, err)
		}
	}
	rt.nudgeReconciler()
	return true
}

// copyComposeCloneData copies the volumes source owns into the stopped copy, on the source's node.
func (rt *Router) copyComposeCloneData(w http.ResponseWriter, r *http.Request, source, clone store.DesiredService) bool {
	owned := ownedVolumeNames(source)
	if len(owned) == 0 {
		return true
	}
	aligned := len(source.Volumes) == len(clone.Volumes) && slices.Equal(owned, ownedVolumeNames(clone))
	if !aligned {
		writeError(w, http.StatusConflict, fmt.Sprintf("stack %q was created and left stopped: the volumes of %s differ from its compose file", clone.AppID, source.Name))
		return false
	}
	plan, ok := rt.planCloneData(w, r, source, clone, "")
	if !ok || plan == nil {
		return ok
	}
	defer plan.done()
	if source.NodeID != "" {
		if err := rt.apps.UpdateServiceNode(r.Context(), clone.Name, source.NodeID); err != nil {
			rt.internalError(w, "api: compose clone: place copy on the source node failed", err, slog.String("service", clone.Name))
			return false
		}
	}
	for _, v := range plan.volumes {
		if err := rt.copyCloneVolume(r, source, clone.Name, plan.runtime, v); err != nil {
			status, msg := importErrorStatus(err)
			rt.logger.Error("api: compose clone: copy volume failed", slog.String("error", err.Error()), slog.String("service", clone.Name), slog.String("volume", v.logical))
			writeError(w, status, fmt.Sprintf("stack %q was created and left stopped: copying volume %q failed: %s", clone.AppID, v.logical, msg))
			return false
		}
	}
	return true
}
