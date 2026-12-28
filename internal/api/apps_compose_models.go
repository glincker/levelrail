package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/models"
	"github.com/glincker/levelrail/internal/store"
)

// composeModelPrefix turns a models: key into an env prefix, falling back to the default.
func composeModelPrefix(key string) string {
	// ref: ae2ef233971a
	p := strings.ToUpper(strings.Map(func(c rune) rune {
		if c < 128 && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return c
		}
		return '_'
	}, key))
	if !modelEnvPrefixRe.MatchString(p) {
		return defaultModelEnvPrefix
	}
	return p
}

// matchComposeModel prefers the model reference over the name.
func matchComposeModel(views []models.View, use compose.ModelUse) (models.View, bool) {
	if use.Ref != "" {
		for _, v := range views {
			if v.Model.ModelRef == use.Ref {
				return v, true
			}
		}
	}
	for _, v := range views {
		if v.Model.Name == use.Key || v.Model.Name == use.Ref {
			return v, true
		}
	}
	return models.View{}, false
}

// selectComposeModel picks the existing model for a use, or says why there is none.
func (rt *Router) selectComposeModel(views []models.View, use compose.ModelUse) (models.View, string) {
	if use.Ref == "" {
		return models.View{}, fmt.Sprintf("models.%s is not declared with a model: reference", use.Key)
	}
	view, found := matchComposeModel(views, use)
	if !found {
		return models.View{}, fmt.Sprintf("model %q is not on this server; add it with \"%s models deploy\" or on the Models page, then deploy again", use.Ref, rt.brand.ClientCommand())
	}
	return view, ""
}

// composeModelUnusable is why a model cannot take a new attachment, empty when it can.
func composeModelUnusable(view models.View) string {
	if view.Model.Deleting {
		return "the model is being deleted"
	}
	if view.BaseURL == "" {
		return "the model has no reachable address yet; set a public hostname or domain for it first"
	}
	return ""
}

func composeModelIgnoredNotice(use compose.ModelUse) string {
	return fmt.Sprintf("service %q: model %q: %s not applied, the model on this server keeps its own settings",
		use.Service, use.Key, strings.Join(use.Ignored, " and "))
}

// previewComposeModels says what a deploy would attach, changing nothing.
// Models the caller cannot read are treated as absent.
func (rt *Router) previewComposeModels(r *http.Request, uses []compose.ModelUse) []composeNoticeResult {
	if len(uses) == 0 {
		return nil
	}
	var out []composeNoticeResult
	add := func(level compose.NoticeLevel, format string, args ...any) {
		out = append(out, composeNoticeResult{Level: string(level), Message: fmt.Sprintf(format, args...)})
	}
	if _, ok := rt.apps.(appModelStore); !ok || rt.models == nil || rt.secrets == nil {
		add(compose.NoticeLevelWarning, "models: nothing will be attached, models and secrets must both be configured on this server")
		return out
	}
	views, err := rt.readableModels(r)
	if err != nil {
		rt.logger.Warn("api: preview compose: list models failed", "error", err.Error())
		add(compose.NoticeLevelWarning, "models: cannot be planned, the model list could not be read")
		return out
	}
	for _, use := range uses {
		if len(use.Ignored) > 0 {
			add(compose.NoticeLevelWarning, "%s", composeModelIgnoredNotice(use))
		}
		view, reason := rt.selectComposeModel(views, use)
		if reason == "" {
			reason = composeModelUnusable(view)
		}
		if reason == "" {
			denied, err := rt.firstDeniedRef(r, AbilityWriteSensitive, []resourceRef{modelRef(view.Model.Name)})
			if err != nil {
				rt.logger.Warn("api: preview compose: permission check failed", "error", err.Error())
				reason = "your permission to attach it could not be checked"
			} else if denied != nil {
				reason = "attaching needs write:sensitive on the app and the model"
			}
		}
		if reason != "" {
			add(compose.NoticeLevelWarning, "service %q: model %q will not be attached: %s", use.Service, use.Key, reason)
			continue
		}
		prefix := composeModelPrefix(use.Key)
		add(compose.NoticeLevelNote, "service %q: model %q will be attached as %s_BASE_URL, %s_NAME and %s_API_KEY",
			use.Service, view.Model.Name, prefix, prefix, prefix)
		if text, differ := composeModelVarsNotice(use.Service, prefix, use); differ {
			add(compose.NoticeLevelWarning, "%s", text)
		}
	}
	return out
}

func (rt *Router) readableModels(r *http.Request) ([]models.View, error) {
	views, err := rt.models.List(r.Context())
	if err != nil {
		return nil, fmt.Errorf("list models: %w", err)
	}
	var out []models.View
	for _, v := range views {
		denied, err := rt.firstDeniedRef(r, AbilityRead, []resourceRef{modelRef(v.Model.Name)})
		if err != nil {
			return nil, fmt.Errorf("check model access: %w", err)
		}
		if denied == nil {
			out = append(out, v)
		}
	}
	return out, nil
}

// composeModelVarsNotice names the variables to read when the file expects others.
func composeModelVarsNotice(service, prefix string, use compose.ModelUse) (string, bool) {
	upper := composeModelPrefix(use.Key)
	endpoint, model := use.EndpointVar, use.ModelVar
	if endpoint == "" {
		endpoint = upper + "_URL"
	}
	if model == "" {
		model = upper + "_MODEL"
	}
	if endpoint == prefix+"_BASE_URL" && model == prefix+"_NAME" {
		return "", false
	}
	return fmt.Sprintf("service %q: model %q: read %s_BASE_URL instead of %s and %s_NAME instead of %s (the key is in %s_API_KEY)",
		service, use.Key, prefix, endpoint, prefix, model, prefix), true
}

// attachComposeModels attaches each referenced model that already exists. The
// caller holds the service name locks. Problems are notices, never a failed deploy.
func (rt *Router) attachComposeModels(r *http.Request, appName string, file *compose.File, services []store.DesiredService, opts composeDeployOpts) []composeNoticeResult {
	if len(file.ModelUses) == 0 {
		return nil
	}
	var out []composeNoticeResult
	warn := func(format string, args ...any) {
		out = append(out, composeNoticeResult{Level: string(compose.NoticeLevelWarning), Message: fmt.Sprintf(format, args...)})
	}
	if opts.preview != nil {
		warn("models: are not attached to previews")
		return out
	}
	db, ok := rt.apps.(appModelStore)
	if !ok || rt.models == nil || rt.secrets == nil {
		warn("models: nothing attached, models and secrets must both be configured on this server")
		return out
	}
	// As in the preview, a model the caller cannot read is absent. A push or system deploy has no caller to check.
	list := rt.readableModels
	if opts.noCaller || systemDeployFrom(r.Context()) {
		list = func(r *http.Request) ([]models.View, error) { return rt.models.List(r.Context()) }
	}
	views, err := list(r)
	if err != nil {
		rt.logger.Warn("api: deploy compose: list models failed", "error", err.Error())
		warn("models: nothing attached, the model list could not be read")
		return out
	}
	for _, use := range file.ModelUses {
		name := appName + "-" + use.Service
		i := slices.IndexFunc(services, func(s store.DesiredService) bool { return s.Name == name })
		if i < 0 {
			continue
		}
		if len(use.Ignored) > 0 {
			warn("%s", composeModelIgnoredNotice(use))
		}
		view, reason := rt.selectComposeModel(views, use)
		if reason != "" {
			warn("service %q: model %q was not attached: %s", use.Service, use.Key, reason)
			continue
		}
		msg, err := rt.attachComposeModel(r, db, name, view, composeModelPrefix(use.Key), opts.noCaller)
		if err != nil {
			rt.logger.Warn("api: deploy compose: attach model failed", "app", name, "model", view.Model.Name, "error", err.Error())
			warn("service %q: model %q could not be attached; attach it from the app's Integrations page", use.Service, view.Model.Name)
			continue
		}
		if msg.refused != "" {
			warn("service %q: model %q was not attached: %s", use.Service, view.Model.Name, msg.refused)
			continue
		}
		if text, differ := composeModelVarsNotice(use.Service, msg.prefix, use); differ {
			warn("%s", text)
		}
	}
	return out
}

type composeModelAttach struct {
	// prefix is the env prefix now serving the model.
	prefix string
	// refused is why nothing was attached, empty on success.
	refused string
}

// attachComposeModel applies the same permission and conflict rules as the attach route.
func (rt *Router) attachComposeModel(r *http.Request, db appModelStore, app string, view models.View, prefix string, noCaller bool) (composeModelAttach, error) {
	ctx := r.Context()
	list, err := db.ListAppModelAttachments(ctx, app)
	if err != nil {
		return composeModelAttach{}, fmt.Errorf("list model attachments: %w", err)
	}
	// An existing attachment grants nothing new, so a push deploy stays quiet about it.
	for _, a := range list {
		if a.ModelName == view.Model.Name {
			return composeModelAttach{prefix: a.EnvPrefix}, nil
		}
	}
	if noCaller {
		return composeModelAttach{refused: "a push deploy has no signed-in user; attach it once by hand or deploy the file yourself"}, nil
	}
	denied, err := rt.firstDeniedRef(r, AbilityWriteSensitive, []resourceRef{appRef(app), modelRef(view.Model.Name)})
	if err != nil {
		return composeModelAttach{}, err
	}
	if denied != nil {
		return composeModelAttach{refused: "attaching needs write:sensitive on the app and the model"}, nil
	}
	if reason := composeModelUnusable(view); reason != "" {
		return composeModelAttach{refused: reason}, nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return composeModelAttach{}, fmt.Errorf("load app: %w", err)
	}
	a := store.AppModelAttachment{AppName: app, ModelName: view.Model.Name, EnvPrefix: prefix, CreatedAt: time.Now().UTC()}
	conflict, err := rt.appModelConflict(ctx, db, svc, a)
	if err != nil {
		return composeModelAttach{}, fmt.Errorf("check env names: %w", err)
	}
	if conflict != "" {
		return composeModelAttach{refused: conflict}, nil
	}
	key, err := rt.models.CreateKey(context.WithoutCancel(ctx), view.Model.Name, models.CreateKeyInput{Name: appModelKeyName(app), CreatedBy: rt.eventActor(r)})
	if err != nil {
		return composeModelAttach{}, fmt.Errorf("create key: %w", err)
	}
	a.KeyID = key.ID
	if err := rt.saveAppModelAttachment(r, db, a, key.Plaintext); err != nil {
		return composeModelAttach{}, err
	}
	return composeModelAttach{prefix: prefix}, nil
}
