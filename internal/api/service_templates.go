package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// serviceTemplateListItem is one entry in GET /api/v1/service-templates:
// deliberately without Compose, so the picker grid's initial load stays
// small; the full body is fetched per-template on selection.
type serviceTemplateListItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Slogan      string `json:"slogan"`
	Description string `json:"description,omitempty"`
	Category    string `json:"category"`
	// Tags are the manifest's search and filter slugs; absent for entries without any.
	Tags                   []string `json:"tags,omitempty"`
	DocumentationURL       string   `json:"documentation_url"`
	RecommendedMemoryBytes int64    `json:"recommended_memory_bytes,omitempty"`
	RequiresGPU            bool     `json:"requires_gpu,omitempty"`
	// RequiresConfiguration reports whether this template's Compose body
	// has an env value compose.ResolveMagicVars can't resolve on its own
	// (no bash-style default, not an auto-generatable SERVICE_ kind): a
	// real secret the operator has to supply. The one-click deploy path
	// (POST .../deploy below) is only safe when this is false; the UI
	// falls back to the full pre-filled wizard step otherwise.
	RequiresConfiguration bool   `json:"requires_configuration"`
	Icon                  string `json:"icon,omitempty"`
	// Installable marks a manifest template: POST .../install takes its env prompts and domains.
	Installable bool `json:"installable,omitempty"`
	// NeedsDatabase and HasVolume are card hints read from the Compose body.
	NeedsDatabase bool `json:"needs_database,omitempty"`
	HasVolume     bool `json:"has_volume,omitempty"`
	// Verified marks a template that passed the last committed live smoke run.
	Verified bool `json:"verified"`
	// ProvenOn is the date of the latest pass, set only while it is inside the freshness window.
	ProvenOn string `json:"proven_on,omitempty"`
	// ProofStatus is proven, stale, failed or none; ProofAgeDays and ImageBytes come from the ledger.
	ProofStatus  string `json:"proof_status"`
	PassedAt     string `json:"passed_at,omitempty"`
	ProofAgeDays int    `json:"proof_age_days,omitempty"`
	ImageBytes   int64  `json:"image_bytes,omitempty"`
	FailReason   string `json:"fail_reason,omitempty"`
	templateFacts
}

// Proof freshness is a runtime setting so operators decide how old a pass may be.
const (
	keyProofFreshnessDays = "catalog.proof_freshness_days"
	envProofFreshnessDays = "LEVELRAIL_CATALOG_PROOF_FRESHNESS_DAYS"
)

func init() {
	runtimesettings.Register(runtimesettings.Definition{
		Key: keyProofFreshnessDays, Category: runtimesettings.CategoryDeploys, Kind: runtimesettings.KindInt,
		Default: "30", Env: envProofFreshnessDays, Apply: runtimesettings.ApplyLive,
		Title:       "Template proof freshness",
		Description: "How many days a passing live smoke run keeps a template's Proven badge. Older passes show no badge and the template stays listed. Applies live.",
	})
}

func (rt *Router) proofWindow(ctx context.Context) time.Duration {
	days := 30
	if rt.runtimeSettings != nil {
		days = rt.runtimeSettings.Int(ctx, keyProofFreshnessDays)
	}
	return time.Duration(days) * 24 * time.Hour
}

var templateDatabaseImage = regexp.MustCompile(`(?m)^\s*image:\s*["']?(?:[\w.\-]+/)*(postgres|postgis|mysql|mariadb|mongo|redis|valkey|clickhouse|timescaledb)\b`)

// templateResourceHints reports whether a Compose body bundles a database image and declares volumes.
func templateResourceHints(compose string) (needsDatabase, hasVolume bool) {
	return templateDatabaseImage.MatchString(compose), strings.Contains(compose, "volumes:")
}

// serviceTemplateDetail is GET /api/v1/service-templates/{id}'s response
// shape: the list item's fields plus the full compose.yaml body, ready
// to pre-fill a deploy form or send straight to
// POST /api/v1/apps/{name}/compose.
type serviceTemplateDetail struct {
	ID                     string               `json:"id"`
	Name                   string               `json:"name"`
	Slogan                 string               `json:"slogan"`
	Description            string               `json:"description,omitempty"`
	Category               string               `json:"category"`
	DocumentationURL       string               `json:"documentation_url"`
	Compose                string               `json:"compose"`
	RecommendedMemoryBytes int64                `json:"recommended_memory_bytes,omitempty"`
	RequiresGPU            bool                 `json:"requires_gpu,omitempty"`
	RequiresConfiguration  bool                 `json:"requires_configuration"`
	Manifest               *catalog.Manifest    `json:"manifest,omitempty"`
	Requirements           catalog.Requirements `json:"requirements"`
	NextSteps              []catalog.NextStep   `json:"next_steps,omitempty"`
	// Access says how to get in after an install. It names the secret that holds a password, never the value.
	Access *catalog.Access `json:"access,omitempty"`
	// Mail lists the variables the app reads for mail; absent when the template does not record them.
	Mail *catalog.Mail `json:"mail,omitempty"`
	templateFacts
	ManagedDatabase *templateManagedDatabase `json:"managed_database,omitempty"`
}

// handleListServiceTemplates handles GET /api/v1/service-templates: the
// full catalog.Templates() catalog, static and in-memory, no store
// involved.
func (rt *Router) handleListServiceTemplates(w http.ResponseWriter, r *http.Request) {
	filter, bad := parseTemplateFilter(r)
	if bad != "" {
		writeError(w, http.StatusBadRequest, bad)
		return
	}
	tpls := availableTemplates()
	out := make([]serviceTemplateListItem, 0, len(tpls))
	now, window := time.Now(), rt.proofWindow(r.Context())
	for _, tpl := range tpls {
		facts := factsFor(tpl)
		if !filter.keep(facts) || !filter.keepTag(tpl.Tags()) {
			continue
		}
		needsDB, hasVol := templateResourceHints(tpl.Compose)
		proof := catalog.ProofFor(tpl, now, window)
		provenOn := ""
		if proof.Status == catalog.ProofProven {
			provenOn = proof.PassedAt
		}
		out = append(out, serviceTemplateListItem{
			ProvenOn:               provenOn,
			ProofStatus:            proof.Status,
			PassedAt:               proof.PassedAt,
			ProofAgeDays:           proof.AgeDays,
			ImageBytes:             proof.ImageBytes,
			FailReason:             proof.FailReason,
			ID:                     tpl.ID,
			Name:                   tpl.Name,
			Slogan:                 tpl.Slogan,
			Description:            tpl.Description,
			Category:               tpl.Category,
			Tags:                   tpl.Tags(),
			DocumentationURL:       tpl.DocumentationURL,
			RecommendedMemoryBytes: tpl.RecommendedMemoryBytes,
			RequiresGPU:            tpl.RequiresGPU,
			RequiresConfiguration:  rt.templateNeedsConfig(tpl.ID),
			Icon:                   manifestIcon(tpl.Manifest),
			Installable:            tpl.Manifest != nil,
			NeedsDatabase:          needsDB,
			HasVolume:              hasVol,
			Verified:               catalog.IsVerified(tpl.ID),
			templateFacts:          facts,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetServiceTemplate handles GET /api/v1/service-templates/{id}:
// one catalog.Templates() entry, or one operator-defined custom template
// (resolveTemplate), including its full Compose body either way.
func (rt *Router) handleGetServiceTemplate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tpl, ok, err := rt.resolveTemplate(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: get service template: resolve failed", err, slog.String("id", id))
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "service template not found")
		return
	}
	// templateView's fields mirror serviceTemplateDetail's exactly (see
	// that type's own doc comment), so this is a plain reshape, not a
	// semantic conversion.
	writeJSON(w, http.StatusOK, serviceTemplateDetail(tpl))
}

// templateView is the common shape handleGetServiceTemplate and
// handleDeployServiceTemplateNow both work with, whichever of
// catalog.Templates() (static) or store.CustomTemplate (operator-defined,
// service_templates_custom.go) resolveTemplate found id in. This is
// what lets a custom template reuse the one-click deploy path with no
// second deploy mechanism: both branches end up as the same templateView.
type templateView struct {
	ID                     string
	Name                   string
	Slogan                 string
	Description            string
	Category               string
	DocumentationURL       string
	Compose                string
	RecommendedMemoryBytes int64
	RequiresGPU            bool
	RequiresConfiguration  bool
	Manifest               *catalog.Manifest
	Requirements           catalog.Requirements
	NextSteps              []catalog.NextStep
	Access                 *catalog.Access
	Mail                   *catalog.Mail
	templateFacts
	ManagedDatabase *templateManagedDatabase
}

// resolveTemplate looks id up in catalog.Templates() first (static, so
// this is a cheap map read via rt.templateRequiresConfig), then falls
// back to rt.customTemplates: catalog IDs are hand-written slugs
// (catalog's own ID convention), custom template IDs are always
// "custom-" prefixed (service_templates_custom.go's newCustomTemplateID),
// so the two ID spaces can never collide. ok is false, with a nil error,
// when id matches neither; a non-nil error means the custom-template
// store lookup itself failed, not that id is merely unknown.
func (rt *Router) resolveTemplate(ctx context.Context, id string) (templateView, bool, error) {
	if tpl, ok := catalog.TemplateByID(id); ok {
		if !templateAvailable(id) {
			return templateView{}, false, nil
		}
		return templateView{
			ID:                     tpl.ID,
			Name:                   tpl.Name,
			Slogan:                 tpl.Slogan,
			Description:            tpl.Description,
			Category:               tpl.Category,
			DocumentationURL:       tpl.DocumentationURL,
			Compose:                tpl.Compose,
			RecommendedMemoryBytes: tpl.RecommendedMemoryBytes,
			RequiresGPU:            tpl.RequiresGPU,
			RequiresConfiguration:  rt.templateNeedsConfig(tpl.ID),
			Manifest:               publicManifest(tpl.Manifest),
			Requirements:           catalog.ComputeRequirementsFor(tpl.Compose, tpl.Manifest),
			NextSteps:              catalog.NextSteps(tpl.ID),
			Access:                 catalog.AccessFor(tpl),
			Mail:                   catalog.MailFor(tpl),
			templateFacts:          factsFor(tpl),
			ManagedDatabase:        managedDatabaseInfo(tpl.ID),
		}, true, nil
	}

	ct, err := rt.customTemplates.GetCustomTemplate(ctx, id)
	if errors.Is(err, store.ErrCustomTemplateNotFound) {
		return templateView{}, false, nil
	}
	if err != nil {
		return templateView{}, false, fmt.Errorf("get custom template %q: %w", id, err)
	}
	if !customTemplateVisible(ctx, ct) {
		return templateView{}, false, nil
	}
	return templateView{
		ID:                    ct.ID,
		Name:                  ct.Name,
		Slogan:                ct.Description,
		Category:              "Custom",
		Compose:               ct.Compose,
		RequiresConfiguration: composeNeedsConfiguration(ct.Compose),
		Requirements:          catalog.ComputeRequirements(ct.Compose),
	}, true, nil
}

// handleDeployServiceTemplateNow handles
// POST /api/v1/service-templates/{id}/deploy: the one-click fast path
// for a template that doesn't need any operator-supplied configuration
// first (Router.templateRequiresConfig below). It deploys the
// template's own Compose body under a freshly generated app name and
// reuses deployComposeBody, the same create-app-from-template core
// POST /api/v1/apps/{name}/compose already uses (apps_compose.go), so
// this is not a second deploy pathway.
//
// A template that does need configuration (a required secret with no
// default) deliberately has no one-click path: this returns 409 rather
// than deploying with an empty or fake secret, and the frontend falls
// back to BrowseTemplatesFields' existing pre-filled wizard step.
func (rt *Router) handleDeployServiceTemplateNow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tpl, ok, err := rt.resolveTemplate(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: deploy service template now: resolve failed", err, slog.String("template", id))
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "service template not found")
		return
	}
	if tpl.RequiresConfiguration {
		writeError(w, http.StatusConflict, "this template needs configuration (a secret with no default) before it can deploy; use the full setup flow instead")
		return
	}

	name, err := rt.generateOneClickAppName(r.Context(), tpl.ID)
	if err != nil {
		rt.internalError(w, "api: deploy service template now: generate app name failed", err, slog.String("template", tpl.ID))
		return
	}

	setup, ok := rt.planTemplateSetup(w, r, name, tpl.Access, tpl.Mail, nil, nil)
	if !ok {
		return
	}

	// isTrial: true, the one-click path's whole point is an obviously-
	// temporary instance the operator tears down from the app detail
	// page's trial banner, not a deploy meant to stick around.
	resp, ok := rt.lockedComposeDeploy(w, r, name, []byte(tpl.Compose), composeDeployOpts{isTrial: true, source: store.ComposeRevisionSourceTemplate, templateID: tpl.ID, setup: setup})
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// oneClickNameMaxAttempts bounds generateOneClickAppName's collision
// retry loop: a random 5-char lowercase-alphanumeric suffix over a
// template ID that's already unique gives an astronomically small
// collision chance, so a handful of attempts is generous, not tight.
const oneClickNameMaxAttempts = 5

// generateOneClickAppName builds a slugified, collision-checked app
// name for a one-click template deploy: the template's own ID (already
// a lowercase-hyphenated slug, see catalog's own ID convention) plus a
// short random suffix, so repeat one-click deploys of the same template
// land as separate apps instead of colliding (SaveApp upserts by ID,
// which would silently overwrite an existing app of the same name).
func (rt *Router) generateOneClickAppName(ctx context.Context, templateID string) (string, error) {
	base := templateID
	if len(base) > 50 {
		base = base[:50]
	}
	for i := 0; i < oneClickNameMaxAttempts; i++ {
		suffix, err := compose.GenerateValue("USER", 5)
		if err != nil {
			return "", fmt.Errorf("generate app name suffix: %w", err)
		}
		candidate := base + "-" + suffix
		if _, err := rt.appCompose.GetAppByName(ctx, candidate); err != nil {
			if errors.Is(err, store.ErrAppNotFound) {
				return candidate, nil
			}
			return "", fmt.Errorf("check app name %q availability: %w", candidate, err)
		}
	}
	return "", fmt.Errorf("could not generate a unique app name for template %q after %d attempts", templateID, oneClickNameMaxAttempts)
}

// computeTemplateRequiresConfig builds Router.templateRequiresConfig:
// one bool per catalog.Templates() entry, keyed by ID, reporting whether
// that template's Compose body has any SERVICE_ magic var
// compose.ResolveMagicVars can't resolve on its own. That's the exact
// same signal handleDeployCompose already turns into a hard "unresolved
// template variable(s)" error at real deploy time, computed once here
// (catalog.Templates() is static for the process lifetime, so NewRouter
// calling this once is instance state, not a package-level cache) with
// a detection-only generate/persist pair that never touches real secret
// storage.
func (rt *Router) templateNeedsConfig(id string) bool {
	rt.templateConfigOnce.Do(func() { rt.templateRequiresConfig = computeTemplateRequiresConfig() })
	return rt.templateRequiresConfig[id]
}

func computeTemplateRequiresConfig() map[string]bool {
	out := make(map[string]bool, len(catalog.Templates()))
	for _, tpl := range catalog.Templates() {
		out[tpl.ID] = composeNeedsConfiguration(tpl.Compose)
	}
	return out
}

// composeNeedsConfiguration reports whether composeBody has any
// SERVICE_ magic var compose.ResolveMagicVars can't resolve on its own:
// the exact same signal handleDeployCompose already turns into a hard
// "unresolved template variable(s)" error at real deploy time. Shared by
// computeTemplateRequiresConfig (catalog.Templates(), computed once at
// startup since that catalog is static for the process lifetime) and
// resolveTemplate's own custom-template branch (computed per request,
// since store.CustomTemplate rows are created and deleted at runtime).
func composeNeedsConfiguration(composeBody string) bool {
	f, err := compose.Parse([]byte(composeBody))
	if err != nil {
		return true
	}
	_, unresolved, err := compose.ResolveMagicVars(f, detectionGenerate, detectionPersist)
	if err != nil {
		return true
	}
	// Elevated templates never take the one-click path: they need the acknowledgement step.
	return len(unresolved) > 0 || catalog.ComputeRequirements(composeBody).Level == catalog.LevelElevated
}

// detectionGenerate/detectionPersist stand in for the real
// generate/persist callbacks handleDeployCompose passes to
// compose.ResolveMagicVars: composeNeedsConfiguration only needs to
// know whether resolution *would* succeed, never a real generated value
// or a real secret write.
func detectionGenerate(_, _ string, _ int) (string, error) { return "x", nil }
func detectionPersist(_, _, _ string) error                { return nil }
