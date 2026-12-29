package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbaccess"
	reconciledb "github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const linkRoleNameMax = 40

type databaseLinkLoginRequest struct {
	App    string `json:"app"`
	Preset string `json:"preset,omitempty"`
}

type databaseLinkLoginResource struct {
	App      string `json:"app"`
	Database string `json:"database"`
	// Supported is false with a Reason when the app cannot get its own login.
	Supported bool     `json:"supported"`
	Reason    string   `json:"reason,omitempty"`
	Role      string   `json:"role"`
	Preset    string   `json:"preset"`
	EnvVars   []string `json:"env_vars"`
	// Current is the login the variables use now, empty for the owner.
	Current string `json:"current,omitempty"`
}

// linkRoleName derives the app's role name. The hash keeps apps apart whose readable parts are
// equal, such as "my-app" and "my.app", so no app can take over the role of another.
func linkRoleName(app string) string {
	// ref: 50c45b459863
	hash := sha256.Sum256([]byte(app))
	suffix := "_" + hex.EncodeToString(hash[:8])
	b := strings.Builder{}
	b.WriteString("app_")
	for _, c := range strings.ToLower(app) {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteRune(c)
		} else {
			b.WriteByte('_')
		}
	}
	name := b.String()
	if len(name) > linkRoleNameMax-len(suffix) {
		name = name[:linkRoleNameMax-len(suffix)]
	}
	return name + suffix
}

// credentialRefs lists the app's variables that carry the database login.
func credentialRefs(svc *store.DesiredService, db string) []string {
	var out []string
	for envVar, ref := range svc.DatabaseEnv {
		if ref.Database != db {
			continue
		}
		switch ref.Field {
		case "url", "read_url", "direct_url", "username", "password":
			out = append(out, envVar)
		}
	}
	slices.Sort(out)
	return out
}

// planLinkLogin loads the app and says whether it can switch. The caller authorizes the app first.
func (rt *Router) planLinkLogin(w http.ResponseWriter, r *http.Request, app, preset string) (databaseLinkLoginResource, *store.DesiredService, bool) {
	var none databaseLinkLoginResource
	if app == "" {
		writeError(w, http.StatusBadRequest, "app is required")
		return none, nil, false
	}
	if preset == "" {
		preset = string(dbaccess.PresetReadWrite)
	}
	if preset != string(dbaccess.PresetReadWrite) && preset != string(dbaccess.PresetReadOnly) {
		writeError(w, http.StatusBadRequest, "preset must be read_only or read_write")
		return none, nil, false
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), app)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return none, nil, false
	}
	if err != nil {
		rt.internalError(w, "api: database link login: load app failed", err, slog.String("name", app))
		return none, nil, false
	}
	name := r.PathValue("name")
	out := databaseLinkLoginResource{App: app, Database: name, Role: linkRoleName(app), Preset: preset, EnvVars: credentialRefs(svc, name), Supported: true}
	if len(out.EnvVars) > 0 {
		out.Current = svc.DatabaseEnv[out.EnvVars[0]].Login
	}
	out.Reason = rt.linkLoginRefusal(r.Context(), name, len(out.EnvVars))
	out.Supported = out.Reason == ""
	if out.EnvVars == nil {
		out.EnvVars = []string{}
	}
	return out, svc, true
}

func (rt *Router) linkLoginRefusal(ctx context.Context, name string, vars int) string {
	d, external, err := rt.lookupAppDatabase(ctx, name)
	switch {
	case err != nil:
		return "the database was not found"
	case external:
		return "external databases manage their own users"
	case d.Engine != store.EnginePostgres:
		return "separate logins are only available for Postgres"
	case reconciledb.PoolerActive(d):
		return "the connection pooler only knows the owner login, turn it off first"
	case rt.secrets == nil:
		return "no master key is configured, so a password cannot be stored"
	case vars == 0:
		return "none of this app's variables carry the database login"
	}
	return ""
}

// handlePlanDatabaseLinkLogin plans a separate database login for a linked app.
func (rt *Router) handlePlanDatabaseLinkLogin(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "app not found"), appRef(q.Get("app"))) {
		return
	}
	plan, _, ok := rt.planLinkLogin(w, r, q.Get("app"), q.Get("preset"))
	if ok {
		writeJSON(w, http.StatusOK, plan)
	}
}

// handleSetDatabaseLinkLogin creates the app's role, stores its password and points the variables at it.
func (rt *Router) handleSetDatabaseLinkLogin(w http.ResponseWriter, r *http.Request) {
	var req databaseLinkLoginRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusNotFound, "app not found"), appRef(req.App)) || !rt.authorizeAgentRefs(w, r, appRef(req.App)) {
		return
	}
	defer lockAppName(req.App)()
	plan, svc, ok := rt.planLinkLogin(w, r, req.App, req.Preset)
	if !ok {
		return
	}
	if !plan.Supported {
		writeError(w, http.StatusUnprocessableEntity, plan.Reason)
		return
	}
	pg, desired, ok := rt.dbAccessTarget(w, r)
	if !ok {
		return
	}
	if plan.Current == plan.Role {
		rt.changeLinkPreset(w, r, pg, desired.Name, plan)
		return
	}
	if err := secrets.AppNamespace(desired.Name); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	ours, err := rt.secrets.Exists(r.Context(), desired.Name, store.LinkRolePasswordKey(plan.Role))
	if err != nil {
		rt.internalError(w, "api: database link login: check password failed", err, slog.String("database", desired.Name))
		return
	}
	if err := rt.dropLinkRoleRecord(r.Context(), desired.Name, plan.Role); err != nil {
		rt.internalError(w, "api: database link login: update record failed", err, slog.String("database", desired.Name))
		return
	}
	password, err := rt.ensureLinkRole(r.Context(), pg, plan.Role, dbaccess.Preset(plan.Preset), ours)
	if err != nil {
		rt.writeDatabaseAccessError(w, "api: database link login: create role failed", desired.Name, err)
		return
	}
	if err := rt.secrets.SetValueGuarded(r.Context(), desired.Name, store.LinkRolePasswordKey(plan.Role), password, true); err != nil {
		rt.internalError(w, "api: database link login: store password failed", err, slog.String("database", desired.Name))
		return
	}
	rt.recordLinkRole(r, desired.Name, plan)
	if !rt.writeLinkLogin(w, r, svc, plan, plan.Role) {
		return
	}
	plan.Current = plan.Role
	writeJSON(w, http.StatusOK, plan)
}

// changeLinkPreset gives the login the app already uses the rights in plan, unless it has them.
func (rt *Router) changeLinkPreset(w http.ResponseWriter, r *http.Request, pg dbaccess.Postgres, database string, plan databaseLinkLoginResource) {
	rec, err := rt.dbAccess.GetDatabaseAccessUser(r.Context(), database, plan.Role)
	if err == nil && rec != nil && rec.Preset == plan.Preset {
		writeJSON(w, http.StatusOK, plan)
		return
	}
	if err == nil {
		err = rt.dropLinkRoleRecord(r.Context(), database, plan.Role)
	}
	if err != nil {
		rt.internalError(w, "api: database link login: update record failed", err, slog.String("database", database))
		return
	}
	if err := pg.SetPreset(r.Context(), plan.Role, dbaccess.Preset(plan.Preset)); err != nil {
		rt.writeDatabaseAccessError(w, "api: database link login: change rights failed", database, err)
		return
	}
	rt.recordLinkRole(r, database, plan)
	writeJSON(w, http.StatusOK, plan)
}

// dropLinkRoleRecord forgets which rights the role has before they change. A failure in between
// then leaves them unknown, and the next request sets them again.
func (rt *Router) dropLinkRoleRecord(ctx context.Context, database, role string) error {
	return rt.dbAccess.MarkDatabaseAccessUserRevoked(ctx, database, role, time.Now())
}

// ensureLinkRole creates the role. An existing one is only reused when we stored its password,
// so a role someone made by hand is never taken over. It gets exactly the rights of preset.
func (rt *Router) ensureLinkRole(ctx context.Context, pg dbaccess.Postgres, role string, preset dbaccess.Preset, ours bool) (string, error) {
	cred, err := pg.Create(ctx, dbaccess.CreateParamsIn{Role: role, Preset: preset, ConnLimit: defaultUserConnLimit})
	if errors.Is(err, dbaccess.ErrRoleExists) && ours {
		if err = pg.SetPreset(ctx, role, preset); err == nil {
			cred, err = pg.Rotate(ctx, role)
		}
	}
	if err != nil {
		return "", fmt.Errorf("login role %q: %w", role, err)
	}
	return cred.Password, nil
}

func (rt *Router) recordLinkRole(r *http.Request, database string, plan databaseLinkLoginResource) {
	id, err := store.NewDatabaseAccessID()
	if err == nil {
		err = rt.dbAccess.RecordDatabaseAccessUser(r.Context(), store.DatabaseAccessUser{
			ID: id, Database: database, Role: plan.Role, Kind: store.DatabaseAccessKindUser, Preset: plan.Preset,
			CreatedBy: rt.accessActor(r).name, CreatedAt: time.Now().UTC().Format(store.DatabaseAccessTimeLayout),
		})
	}
	if err != nil {
		rt.logger.Warn("api: database link login: record failed", slog.String("database", database), slog.String("error", err.Error()))
	}
	rt.auditDatabaseAccess(r, dbaccess.ActionUserCreate, database, plan.Role, http.StatusOK)
}

func (rt *Router) writeLinkLogin(w http.ResponseWriter, r *http.Request, svc *store.DesiredService, plan databaseLinkLoginResource, login string) bool {
	target := *svc
	target.DatabaseEnv = maps.Clone(svc.DatabaseEnv)
	for _, envVar := range plan.EnvVars {
		ref := target.DatabaseEnv[envVar]
		ref.Login = login
		target.DatabaseEnv[envVar] = ref
	}
	contractDone, ok := rt.envContractWriteGuardService(w, r, svc, &target)
	if !ok {
		return false
	}
	for _, envVar := range plan.EnvVars {
		ref := svc.DatabaseEnv[envVar]
		ref.Login = login
		if err := rt.apps.SetServiceDatabaseEnvVar(r.Context(), plan.App, envVar, &ref); err != nil {
			rt.internalError(w, "api: database link login: save variables failed", err, slog.String("name", plan.App))
			return false
		}
	}
	contractDone()
	title := "Uses its own database login"
	if login == "" {
		title = "Uses the database owner login again"
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: plan.App, Kind: store.AppEventEnvChange, Keys: plan.EnvVars, Title: title, Detail: plan.Database})
	rt.nudgeReconciler()
	return true
}

// handleUndoDatabaseLinkLogin points the variables back at the owner. The role stays, because
// running containers still use it until the redeploy finishes.
func (rt *Router) handleUndoDatabaseLinkLogin(w http.ResponseWriter, r *http.Request) {
	app, err := url.QueryUnescape(r.URL.Query().Get("app"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "app is not valid")
		return
	}
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusNotFound, "app not found"), appRef(app)) || !rt.authorizeAgentRefs(w, r, appRef(app)) {
		return
	}
	defer lockAppName(app)()
	plan, svc, ok := rt.planLinkLogin(w, r, app, "")
	if !ok {
		return
	}
	if plan.Current != "" && !rt.writeLinkLogin(w, r, svc, plan, "") {
		return
	}
	plan.Current = ""
	writeJSON(w, http.StatusOK, plan)
}

// boundLoginValue resolves a variable of an app with its own login, never showing the owner's.
func (rt *Router) boundLoginValue(ctx context.Context, ref store.DatabaseEnvRef) (string, bool) {
	if ref.Field == "username" {
		return ref.Login, true
	}
	if rt.secrets == nil || secrets.AppNamespace(ref.Database) != nil {
		return "", false
	}
	password, err := rt.secrets.Resolve(ctx, ref.Database, store.LinkRolePasswordKey(ref.Login))
	if err != nil {
		return "", false
	}
	if ref.Field == "password" {
		return password, true
	}
	d, external, err := rt.lookupAppDatabase(ctx, ref.Database)
	if err != nil || external {
		return "", false
	}
	raw, ok := rt.boundDatabaseURL(ctx, d)
	if !ok {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	u.User = url.UserPassword(ref.Login, password)
	return u.String(), true
}
