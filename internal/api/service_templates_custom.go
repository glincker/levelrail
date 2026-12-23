package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/store"
)

// customTemplateIDPrefix keeps a custom template's ID disjoint from
// every catalog.Template.ID, a hand-written lowercase slug.
const customTemplateIDPrefix = "custom-"

// saveAppAsTemplateRequest is POST /api/v1/apps/{name}/save-as-template's
// body.
type saveAppAsTemplateRequest struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// customTemplateListItem is one entry in GET /api/v1/templates/custom,
// the operator-defined counterpart to serviceTemplateListItem: no
// Compose body, so a "Your templates" grid's initial load stays small
// the same way the built-in catalog's own list endpoint does.
type customTemplateListItem struct {
	ID                    string `json:"id"`
	Name                  string `json:"name"`
	Description           string `json:"description"`
	SourceApp             string `json:"source_app,omitempty"`
	RequiresConfiguration bool   `json:"requires_configuration"`
	CreatedAt             string `json:"created_at"`
}

// customTemplateDetail is POST /api/v1/apps/{name}/save-as-template's
// response: the list item plus the derived compose body and which env
// keys ended up required, so the save confirmation dialog has
// something to render without a second round trip.
type customTemplateDetail struct {
	ID                    string   `json:"id"`
	Name                  string   `json:"name"`
	Description           string   `json:"description"`
	SourceApp             string   `json:"source_app,omitempty"`
	Compose               string   `json:"compose"`
	RequiresConfiguration bool     `json:"requires_configuration"`
	RequiredEnvKeys       []string `json:"required_env_keys,omitempty"`
	CreatedAt             string   `json:"created_at"`
}

// handleSaveAppAsTemplate handles POST /api/v1/apps/{name}/save-as-template:
// derives a compose.yaml from name's current desired state
// (single-service or every member of a multi-service app, see
// resolveAppServices) and saves it as a store.CustomTemplate. No real
// secret value is ever captured: see compose.FromDesiredServices.
func (rt *Router) handleSaveAppAsTemplate(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	var req saveAppAsTemplateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	services, appID, err := rt.resolveAppServices(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: save app as template: resolve app failed", err, slog.String("name", name))
		return
	}

	appName := name
	if appID != "" {
		appName = appID
	}
	safe := make([]store.DesiredService, 0, len(services))
	for _, svc := range services {
		safe = append(safe, templateSafeService(svc))
	}
	composeBody, err := compose.FromDesiredServices(appName, safe)
	if err != nil {
		rt.internalError(w, "api: save app as template: derive compose failed", err, slog.String("name", name))
		return
	}

	id, err := newCustomTemplateID()
	if err != nil {
		rt.internalError(w, "api: save app as template: generate id failed", err, slog.String("name", name))
		return
	}

	_, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		principalID = ""
	}

	owner, err := rt.appTemplateOwner(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: save app as template: resolve team failed", err, slog.String("name", name))
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	tpl := store.CustomTemplate{
		ID:              id,
		Name:            req.Name,
		Description:     req.Description,
		Compose:         composeBody,
		SourceApp:       name,
		CreatedBy:       principalID,
		TeamID:          owner.TeamID,
		SourceProjectID: owner.ProjectID,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := rt.customTemplates.SaveCustomTemplate(r.Context(), tpl); err != nil {
		rt.internalError(w, "api: save app as template: save failed", err, slog.String("name", name))
		return
	}

	writeJSON(w, http.StatusCreated, customTemplateDetail{
		ID:                    tpl.ID,
		Name:                  tpl.Name,
		Description:           tpl.Description,
		SourceApp:             tpl.SourceApp,
		Compose:               tpl.Compose,
		RequiresConfiguration: composeNeedsConfiguration(tpl.Compose),
		RequiredEnvKeys:       requiredEnvKeys(tpl.Compose),
		CreatedAt:             tpl.CreatedAt,
	})
}

// handleListCustomTemplates handles GET /api/v1/templates/custom: every
// operator-defined template, oldest first, without each one's Compose
// body (matching handleListServiceTemplates' own "list is for browsing,
// get is for the full body" split).
func (rt *Router) handleListCustomTemplates(w http.ResponseWriter, r *http.Request) {
	templates, err := rt.customTemplates.ListCustomTemplates(r.Context())
	if err != nil {
		rt.internalError(w, "api: list custom templates failed", err)
		return
	}
	out := make([]customTemplateListItem, 0, len(templates))
	for _, t := range templates {
		if !customTemplateVisible(r.Context(), t) {
			continue
		}
		out = append(out, customTemplateListItem{
			ID:                    t.ID,
			Name:                  t.Name,
			Description:           t.Description,
			SourceApp:             t.SourceApp,
			RequiresConfiguration: composeNeedsConfiguration(t.Compose),
			CreatedAt:             t.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleDeleteCustomTemplate handles DELETE /api/v1/templates/custom/{id}.
func (rt *Router) handleDeleteCustomTemplate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	// Another team's template answers 404, same as a missing one.
	ct, err := rt.customTemplates.GetCustomTemplate(r.Context(), id)
	role := customTemplateRole(r.Context(), ct)
	if err == nil && role == "" {
		err = store.ErrCustomTemplateNotFound
	}
	if err == nil {
		_, _, abilities, perr := rt.callerPrincipal(r)
		if perr != nil {
			rt.internalError(w, "api: delete custom template: principal failed", perr, slog.String("id", id))
			return
		}
		team := ct.TeamID
		if team == "" {
			team = store.DefaultTeamID
		}
		if !hasAbility(capAbilities(abilities, team, role), AbilityWrite) {
			writeError(w, http.StatusForbidden, msgTeamRoleTooLow)
			return
		}
	}
	if err == nil {
		err = rt.customTemplates.DeleteCustomTemplate(r.Context(), id)
	}
	if err != nil {
		if errors.Is(err, store.ErrCustomTemplateNotFound) {
			writeError(w, http.StatusNotFound, "custom template not found")
			return
		}
		rt.internalError(w, "api: delete custom template failed", err, slog.String("id", id))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// resolveAppServices returns every store.DesiredService behind name
// plus the owning store.App.ID, if any. Mirrors handleGetAppGroup's own
// two-step lookup (apps_group.go): service name first, then app name.
func (rt *Router) resolveAppServices(ctx context.Context, name string) ([]store.DesiredService, string, error) {
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		app, err := rt.appGroups.GetAppByName(ctx, name)
		if errors.Is(err, store.ErrAppNotFound) {
			return nil, "", store.ErrServiceNotFound
		}
		if err != nil {
			return nil, "", fmt.Errorf("get app %q: %w", name, err)
		}
		services, err := rt.appGroups.ListServicesByApp(ctx, app.ID)
		if err != nil {
			return nil, "", fmt.Errorf("list services for app %q: %w", app.ID, err)
		}
		if len(services) == 0 {
			return nil, "", store.ErrServiceNotFound
		}
		return services, app.ID, nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("get service %q: %w", name, err)
	}

	if svc.AppID == "" {
		return []store.DesiredService{*svc}, "", nil
	}
	services, err := rt.appGroups.ListServicesByApp(ctx, svc.AppID)
	if err != nil {
		return nil, "", fmt.Errorf("list services for app %q: %w", svc.AppID, err)
	}
	return services, svc.AppID, nil
}

// requiredEnvKeys lists every unresolved env key composeNeedsConfiguration
// only boils down to a bool, for the save-as-template confirmation dialog.
func requiredEnvKeys(composeBody string) []string {
	f, err := compose.Parse([]byte(composeBody))
	if err != nil {
		return nil
	}
	_, unresolved, err := compose.ResolveMagicVars(f, detectionGenerate, detectionPersist)
	if err != nil {
		return nil
	}
	keys := make([]string, 0, len(unresolved))
	seen := make(map[string]bool, len(unresolved))
	for _, u := range unresolved {
		if seen[u.EnvKey] {
			continue
		}
		seen[u.EnvKey] = true
		keys = append(keys, u.EnvKey)
	}
	return keys
}

// newCustomTemplateID mints a customTemplateIDPrefix-prefixed random ID.
func newCustomTemplateID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate custom template id: %w", err)
	}
	return customTemplateIDPrefix + hex.EncodeToString(buf), nil
}

// maxCustomTemplateImportBytes bounds the import body; compose files are small text.
const maxCustomTemplateImportBytes = 256 << 10

var (
	customTemplateImportIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)
	customTemplateVarRe      = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
)

// importCustomTemplateRequest is POST /api/v1/templates/custom's body.
// Variables names the ${NAME} placeholders the operator fills in at deploy.
type importCustomTemplateRequest struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	ComposeYAML string `json:"compose_yaml"`
	// URL is an https address to download the compose file from instead of sending compose_yaml.
	URL       string   `json:"url,omitempty"`
	Variables []string `json:"variables,omitempty"`
}

// importCustomTemplateResponse omits the compose body so an imported file is never echoed back.
type importCustomTemplateResponse struct {
	ID                    string   `json:"id"`
	Name                  string   `json:"name"`
	Description           string   `json:"description"`
	RequiresConfiguration bool     `json:"requires_configuration"`
	RequiredEnvKeys       []string `json:"required_env_keys,omitempty"`
	Variables             []string `json:"variables,omitempty"`
	CreatedAt             string   `json:"created_at"`
}

// handleImportCustomTemplate handles POST /api/v1/templates/custom: saves an
// operator-written compose file as a custom template, with the same compose
// parse the install and deploy paths use.
func (rt *Router) handleImportCustomTemplate(w http.ResponseWriter, r *http.Request) {
	var req importCustomTemplateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCustomTemplateImportBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.ID, req.Name = strings.TrimSpace(req.ID), strings.TrimSpace(req.Name)
	if !customTemplateImportIDRe.MatchString(req.ID) {
		writeError(w, http.StatusBadRequest, "id must be 2 to 63 lowercase letters, digits or dashes")
		return
	}
	if req.Name == "" || len(req.Name) > 120 || len(req.Description) > 2000 {
		writeError(w, http.StatusBadRequest, "name is required (up to 120 characters) and description is limited to 2000")
		return
	}
	if strings.TrimSpace(req.URL) != "" {
		if strings.TrimSpace(req.ComposeYAML) != "" {
			writeError(w, http.StatusBadRequest, "send either compose_yaml or url, not both")
			return
		}
		body, ferr := rt.loadTemplateImportURL(r, req.URL)
		if ferr != nil {
			writeError(w, http.StatusUnprocessableEntity, ferr.Error())
			return
		}
		req.ComposeYAML = body
	}
	if strings.TrimSpace(req.ComposeYAML) == "" {
		writeError(w, http.StatusBadRequest, "compose_yaml or url is required")
		return
	}
	if _, builtin := catalog.TemplateByID(req.ID); builtin {
		writeError(w, http.StatusConflict, "id is used by a built-in template")
		return
	}
	if _, err := rt.customTemplates.GetCustomTemplate(r.Context(), req.ID); err == nil {
		writeError(w, http.StatusConflict, "a custom template with this id already exists")
		return
	} else if !errors.Is(err, store.ErrCustomTemplateNotFound) {
		rt.internalError(w, "api: import custom template: lookup failed", err, slog.String("id", req.ID))
		return
	}
	f, err := compose.Parse([]byte(req.ComposeYAML))
	if err != nil || len(f.Services) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "compose_yaml is not a valid compose file with at least one service")
		return
	}
	for _, v := range req.Variables {
		if !customTemplateVarRe.MatchString(v) || !strings.Contains(req.ComposeYAML, v) {
			writeError(w, http.StatusUnprocessableEntity, "each variable must be an upper case name used in compose_yaml")
			return
		}
	}

	_, principalID, _, perr := rt.callerPrincipal(r)
	if perr != nil {
		principalID = ""
	}
	now := time.Now().UTC().Format(time.RFC3339)
	tpl := store.CustomTemplate{ID: req.ID, Name: req.Name, Description: req.Description, Compose: req.ComposeYAML, CreatedBy: principalID, CreatedAt: now, UpdatedAt: now, Variables: req.Variables}
	if err := rt.customTemplates.SaveCustomTemplate(r.Context(), tpl); err != nil {
		rt.internalError(w, "api: import custom template: save failed", err, slog.String("id", req.ID))
		return
	}
	writeJSON(w, http.StatusCreated, importCustomTemplateResponse{
		ID: tpl.ID, Name: tpl.Name, Description: tpl.Description,
		RequiresConfiguration: composeNeedsConfiguration(tpl.Compose),
		RequiredEnvKeys:       requiredEnvKeys(tpl.Compose),
		Variables:             tpl.Variables,
		CreatedAt:             tpl.CreatedAt,
	})
}
