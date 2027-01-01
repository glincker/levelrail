package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// applyComposeBase runs under the app lock for an in-place edit: it refuses a
// file based on an older revision and loads that revision's ${VAR} values as a fallback.
func (rt *Router) applyComposeBase(w http.ResponseWriter, r *http.Request, appID string, opts *composeDeployOpts) bool {
	// ref: 2635879d5556
	revs := rt.composeRevisionStore()
	if revs == nil {
		writeError(w, http.StatusNotImplemented, "compose history is not available on this store")
		return false
	}
	latest, err := revs.GetComposeRevision(r.Context(), appID, 0)
	if errors.Is(err, store.ErrComposeRevisionNotFound) {
		writeError(w, http.StatusConflict, "this app has no compose file to edit")
		return false
	}
	if err != nil {
		rt.internalError(w, "api: compose: edit: load latest failed", err, slog.String("app", appID))
		return false
	}
	if latest.Revision != opts.baseRevision {
		writeError(w, http.StatusConflict, "the compose file changed since you opened it, reload and apply your edit again")
		return false
	}
	members, err := rt.appGroups.ListServicesByApp(r.Context(), appID)
	if err != nil {
		rt.internalError(w, "api: compose: edit: list services failed", err, slog.String("app", appID))
		return false
	}
	// With no service left the name may have a new owner, who must not get the old values.
	if len(members) == 0 {
		return true
	}
	saved, err := rt.loadComposeVariables(r.Context(), appID, latest.Revision)
	if err != nil {
		rt.internalError(w, "api: compose: edit: load variables failed", err, slog.String("app", appID))
		return false
	}
	opts.saved = saved
	return true
}

// composeReuse decides which stored values a deploy may put into a compose file.
type composeReuse struct {
	// supplied are the names the caller sent a value for; those are free to use anywhere.
	supplied map[string]bool
	// saved are values only the base revision holds, so nothing current backs them.
	saved map[string]string
	// masked are the current env names reads hide.
	masked map[string]bool
	// ran is what the last revision's fields produced with the values it ran with.
	ran map[compose.FieldRef]compose.Filled
}

// fillComposeSourced fills file and external secrets. On a redeploy only values
// sent with this request count, so a stored variable never moves into a file.
func fillComposeSourced(app string, file *compose.File, previous []store.DesiredService, opts composeDeployOpts) []compose.MissingVar {
	vars := file.InterpVars
	if len(previous) > 0 {
		vars = map[string]string{}
		maps.Copy(vars, opts.interpEnv)
		maps.Copy(vars, opts.variables)
	}
	return file.FillSourced(vars, func(service, path string) bool {
		return slices.ContainsFunc(previous, func(svc store.DesiredService) bool {
			return svc.Name == app+"-"+service && slices.ContainsFunc(svc.Files, func(f store.ServiceFile) bool { return f.Secret && f.Path == path })
		})
	})
}

// fillComposeVariables sets file.InterpVars, current values over saved ones, and leaves alone what an
// unchanged line already became: a rotated value stays and a converted one stays a secret. The kept
// names are returned per service key, with the check refuseMovedValues runs on the resolved file (nil
// when nothing needs checking). False means a response was written.
func (rt *Router) fillComposeVariables(w http.ResponseWriter, r *http.Request, app string, file *compose.File, previous []store.DesiredService, opts composeDeployOpts) (map[string][]string, *composeReuse, bool) {
	current := appInterpVars(previous)
	reuse := composeReuse{supplied: map[string]bool{}, saved: maps.Clone(opts.saved)}
	for _, svc := range previous {
		maps.DeleteFunc(reuse.saved, func(k, _ string) bool { return storedAsSecretRef(svc, k) })
	}
	maps.DeleteFunc(reuse.saved, func(k, _ string) bool { _, ok := current[k]; return ok })
	file.InterpVars = maps.Clone(reuse.saved)
	if file.InterpVars == nil {
		file.InterpVars = map[string]string{}
	}
	maps.Copy(file.InterpVars, current)
	for k, v := range opts.interpEnv {
		// Prompted command values never join InterpVars, so env, user and working_dir cannot read them.
		if !promptedSecretKeyRe.MatchString(k) {
			file.InterpVars[k] = v
			reuse.supplied[k] = true
		}
	}
	for k, v := range opts.variables {
		file.InterpVars[k] = v
		reuse.supplied[k] = true
	}
	if len(previous) == 0 {
		return nil, nil, true
	}
	base, revision, err := rt.latestComposeFile(r.Context(), app)
	if err != nil {
		rt.internalError(w, "api: compose: load the last revision failed", err, slog.String("app", app))
		return nil, nil, false
	}
	// No check when there is no caller to protect from, or one who may read secrets.
	free := opts.noCaller || opts.approved || opts.preview != nil || systemDeployFrom(r.Context())
	if !free {
		denied, err := rt.firstDeniedRef(r, AbilityReadSensitive, []resourceRef{appRef(app)})
		if err != nil {
			rt.internalError(w, "api: compose: secret read check failed", err, slog.String("app", app))
			return nil, nil, false
		}
		free = denied == nil
	}
	if !free {
		if reuse.masked, err = rt.maskedAppEnv(r.Context(), previous); err != nil {
			rt.internalError(w, "api: compose: load env settings failed", err, slog.String("app", app))
			return nil, nil, false
		}
	}
	serviceKeys := slices.Sorted(maps.Keys(file.Services))
	prevByKey, baseByKey := map[string]store.DesiredService{}, map[string]compose.Service{}
	for _, svc := range previous {
		prevByKey[strings.TrimPrefix(svc.Name, app+"-")] = svc
	}
	if base != nil {
		baseByKey = base.Services
	}
	kept, rotated := map[string][]string{}, map[string]string{}
	for _, key := range serviceKeys {
		env, prev := file.Services[key].Environment, prevByKey[key]
		for _, envKey := range slices.Sorted(maps.Keys(env)) {
			text := env[envKey]
			baseText, had := baseByKey[key].Environment[envKey]
			switch reuse.keep(file, prev, envKey, text, had && baseText == text) {
			case composeKeepRef:
				delete(env, envKey)
				kept[key] = append(kept[key], envKey)
			case composeKeepValue:
				env[envKey] = strings.ReplaceAll(prev.Env[envKey], "$", "$$")
				if m := wholeVarRe.FindStringSubmatch(text); m != nil {
					rotated[m[1]+m[2]] = prev.Env[envKey]
				}
			case composeKeepNothing:
			}
		}
	}
	// Merged before the check, which has to see the values the deploy will really use. The revision being
	// written then holds them too, so a later rollback to it brings the value in use back.
	maps.Copy(file.InterpVars, rotated)
	if free {
		return kept, nil, true
	}
	// Resolved last, as resolving consumes base.
	if base != nil {
		ran, err := rt.loadComposeVariables(r.Context(), app, revision)
		if err != nil {
			rt.internalError(w, "api: compose: load the last revision's variables failed", err, slog.String("app", app))
			return nil, nil, false
		}
		reuse.ran = base.FilledWith(ran)
	}
	return kept, &reuse, true
}

// stored reports whether name fills a value the caller neither sent nor can read.
func (u *composeReuse) stored(file *compose.File, name string) bool {
	_, saved := u.saved[name]
	return file.InterpVars[name] != "" && !u.supplied[name] && (saved || u.masked[name])
}

// refuseMovedValues answers true, with the response written, unless every field that reads a stored
// value produced what the same field of the last revision did, with that value written there.
func refuseMovedValues(w http.ResponseWriter, file *compose.File, u *composeReuse) bool {
	if u == nil {
		return false
	}
	moved := map[string]bool{}
	for ref, now := range file.Filled() {
		ran := u.ran[ref]
		for name := range now.Reads {
			if u.stored(file, name) && (now.Failed || !ran.Reads[name] || !slices.Equal(now.Text, ran.Text)) {
				moved[name] = true
			}
		}
	}
	if len(moved) == 0 {
		return false
	}
	// Every place reading a refused name is listed, so the answer never singles out a matching one.
	var missing []compose.MissingVar
	for ref, now := range file.Filled() {
		at := ref.Key
		switch ref.Field {
		case compose.FieldEnv:
		case compose.FieldLabels:
			at = ref.Field + "." + ref.Key
		default:
			at = ref.Field
		}
		for name := range now.Reads {
			if moved[name] {
				missing = append(missing, compose.MissingVar{Name: name, Message: "used in " + ref.Service + "." + at})
			}
		}
	}
	slices.SortFunc(missing, func(a, b compose.MissingVar) int {
		return cmp.Or(strings.Compare(a.Message, b.Message), strings.Compare(a.Name, b.Name))
	})
	names := make([]string, len(missing))
	for i, m := range missing {
		names[i] = m.Name + " (" + m.Message + ")"
	}
	writeJSON(w, http.StatusBadRequest, missingVariablesError{
		apiError: apiError{Error: "a stored value cannot be moved to a new place without the read:sensitive ability, send the value again: " + strings.Join(names, ", "),
			Code: errorCodeForStatus(http.StatusBadRequest), RequestID: w.Header().Get(requestIDHeader)},
		MissingVariables: missing,
	})
	return true
}

// maskedAppEnv lists the env names reads hide on any of services.
func (rt *Router) maskedAppEnv(ctx context.Context, services []store.DesiredService) (map[string]bool, error) {
	masked := map[string]bool{}
	for _, svc := range services {
		settings, ok := rt.envSettingsFor(ctx, svc.Name)
		if !ok {
			return nil, fmt.Errorf("env settings of %q are not readable", svc.Name)
		}
		_, meta := envredact.Map(svc.Env, settings.SensitiveOverrides)
		for k, m := range meta {
			masked[k] = masked[k] || m.Sensitive
		}
	}
	return masked, nil
}

// composeBuildVars are the variables an uploaded file's build: blocks may read. A build arg ends up in
// the image and the build log, so names the caller cannot read are withheld unless sent again.
func (rt *Router) composeBuildVars(r *http.Request, app string, members []store.DesiredService, supplied map[string]string) (vars map[string]string, withheld map[string]bool, err error) {
	vars = appInterpVars(members)
	denied, err := rt.firstDeniedRef(r, AbilityReadSensitive, []resourceRef{appRef(app)})
	if err != nil {
		return nil, nil, fmt.Errorf("secret read check: %w", err)
	}
	if denied != nil {
		if withheld, err = rt.maskedAppEnv(r.Context(), members); err != nil {
			return nil, nil, err
		}
		maps.DeleteFunc(withheld, func(k string, hidden bool) bool { _, sent := supplied[k]; return !hidden || sent })
		maps.DeleteFunc(vars, func(k, _ string) bool { return withheld[k] })
	}
	maps.Copy(vars, supplied)
	return vars, withheld, nil
}

// wholeVarRe matches a line that is one variable and nothing else, so its value is the variable's.
var wholeVarRe = lazyre.New(`^\$(?:\{([A-Za-z_][A-Za-z0-9_]*)(?::?[-?][^${}]*)?\}|([A-Za-z_][A-Za-z0-9_]*))$`)

type composeKeep int

const (
	composeKeepNothing composeKeep = iota
	composeKeepRef
	composeKeepValue
)

// keep reports whether env line envKey stays what prev holds instead of being filled in again.
func (u composeReuse) keep(file *compose.File, prev store.DesiredService, envKey, text string, unchanged bool) composeKeep {
	refs := compose.VarRefs(text)
	if len(refs) == 0 || len(compose.FindMagicVars(text)) > 0 || slices.ContainsFunc(refs, func(n string) bool { return u.supplied[n] }) {
		return composeKeepNothing
	}
	unset := slices.ContainsFunc(refs, func(n string) bool { _, ok := file.InterpVars[n]; return !ok })
	if (unchanged || unset) && storedAsSecretRef(prev, envKey) {
		return composeKeepRef
	}
	fromSaved := slices.ContainsFunc(refs, func(n string) bool { _, ok := u.saved[n]; return ok })
	if _, has := prev.Env[envKey]; has && unchanged && fromSaved {
		return composeKeepValue
	}
	return composeKeepNothing
}

// storedAsSecretRef reports whether svc gets name from a secret, a vault or a database, not plain env.
func storedAsSecretRef(svc store.DesiredService, name string) bool {
	_, vault := svc.VaultEnv[name]
	_, database := svc.DatabaseEnv[name]
	return vault || database || slices.ContainsFunc(svc.SecretEnv, func(ref store.SecretEnvRef) bool { return ref.Name == name })
}

// carryKeptRefs puts the refs fillComposeVariables kept back on the translated services; database
// refs already come back through applyDatabaseLinks. It returns the kept secret names per service key.
func carryKeptRefs(app string, services, previous []store.DesiredService, kept map[string][]string) map[string][]string {
	secretNames := map[string][]string{}
	for i := range services {
		key := strings.TrimPrefix(services[i].Name, app+"-")
		at := slices.IndexFunc(previous, func(p store.DesiredService) bool { return p.Name == services[i].Name })
		if at < 0 {
			continue
		}
		for _, name := range kept[key] {
			if ref, ok := previous[at].VaultEnv[name]; ok {
				if services[i].VaultEnv == nil {
					services[i].VaultEnv = map[string]store.VaultEnvRef{}
				}
				services[i].VaultEnv[name] = ref
			}
			if slices.ContainsFunc(previous[at].SecretEnv, func(ref store.SecretEnvRef) bool { return ref.Name == name }) {
				secretNames[key] = append(secretNames[key], name)
			}
		}
	}
	return secretNames
}

// latestComposeFile is the parsed newest revision and its number, nil when there is none to compare with.
func (rt *Router) latestComposeFile(ctx context.Context, app string) (*compose.File, int, error) {
	revs := rt.composeRevisionStore()
	if revs == nil {
		return nil, 0, nil
	}
	rev, err := revs.GetComposeRevision(ctx, app, 0)
	if errors.Is(err, store.ErrComposeRevisionNotFound) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("load compose revision: %w", err)
	}
	file, err := compose.Parse([]byte(rev.Compose))
	if err != nil {
		// Written by an older version; with no base every reuse counts as a new place.
		return nil, 0, nil
	}
	return file, rev.Revision, nil
}

// forgetComposeVariables removes what filled svc's env names from every saved revision, so an edit or a
// rollback cannot bring a value that became a secret back as plain text.
func (rt *Router) forgetComposeVariables(ctx context.Context, svc store.DesiredService, names ...string) error {
	if rt.secrets == nil || svc.AppID == "" || len(names) == 0 {
		return nil
	}
	ns := composeVariablesNamespace(svc.AppID)
	if err := secrets.AppNamespace(ns); err != nil {
		return fmt.Errorf("compose variables: %w", err)
	}
	keys, err := rt.secrets.ListKeys(ctx, ns)
	if err != nil {
		return fmt.Errorf("list compose variables: %w", err)
	}
	for _, k := range keys {
		revision, err := strconv.Atoi(strings.TrimPrefix(k.Key, composeVariablesKeyPrefix))
		if err != nil {
			continue
		}
		vars, err := rt.loadComposeVariables(ctx, svc.AppID, revision)
		if err != nil {
			return err
		}
		drop := slices.Clone(names)
		env, err := rt.revisionEnv(ctx, svc, revision)
		if err != nil {
			return err
		}
		for _, name := range names {
			drop = append(drop, compose.VarRefs(env[name])...)
		}
		before := len(vars)
		maps.DeleteFunc(vars, func(name, _ string) bool { return slices.Contains(drop, name) })
		if len(vars) == before {
			continue
		}
		raw, err := json.Marshal(vars)
		if err == nil {
			err = rt.secrets.SetValueGuarded(ctx, ns, k.Key, string(raw), true)
		}
		if err != nil {
			return fmt.Errorf("rewrite compose variables: %w", err)
		}
	}
	return nil
}

// revisionEnv is the env text svc had in a saved revision, nil when that revision is gone or unreadable.
func (rt *Router) revisionEnv(ctx context.Context, svc store.DesiredService, revision int) (map[string]string, error) {
	revs := rt.composeRevisionStore()
	if revs == nil {
		return nil, nil
	}
	rev, err := revs.GetComposeRevision(ctx, svc.AppID, revision)
	if errors.Is(err, store.ErrComposeRevisionNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load compose revision %d: %w", revision, err)
	}
	file, err := compose.Parse([]byte(rev.Compose))
	if err != nil {
		return nil, nil
	}
	return file.Services[strings.TrimPrefix(svc.Name, svc.AppID+"-")].Environment, nil
}
