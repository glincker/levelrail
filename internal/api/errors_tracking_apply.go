package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const (
	sentryDSNKey                = "SENTRY_DSN"
	errCodeErrorTrackingHasDSN  = "error_tracking_dsn_exists"
	errorTrackingWillAdd        = "will_add"
	errorTrackingUpdates        = "will_update"
	errorTrackingUserSet        = "user_set"
	errorTrackingWillRemove     = "will_remove"
	errorTrackingNothingApplied = "not_set"
)

type errorTrackingApplyRequest struct {
	// Preview reports the env change without making it.
	Preview bool `json:"preview,omitempty"`
	// Remove takes SENTRY_DSN off the app and drops its ingest key.
	Remove bool `json:"remove,omitempty"`
	// Overwrite allows replacing a SENTRY_DSN that points elsewhere.
	Overwrite bool `json:"overwrite,omitempty"`
	// Confirm is required when the app is in a protected environment.
	Confirm bool `json:"confirm,omitempty"`
}

type errorTrackingApplyResource struct {
	Enabled  bool                 `json:"enabled"`
	Key      string               `json:"key"`
	State    string               `json:"state"`
	Redeploy bool                 `json:"redeploy"`
	Applied  bool                 `json:"applied"`
	Deploy   *traceSwitchRedeploy `json:"deploy,omitempty"`
}

// dsnIsOurs reports whether dsn points at this control plane's ingest path, or carries the app's own
// ingest key, which still proves it after the dashboard address changed.
func dsnIsOurs(dsn, base, key string) bool {
	// ref: b0098453f33d
	u, err := url.Parse(dsn)
	if err != nil || dsn == "" {
		return false
	}
	if key != "" && u.User.Username() == key {
		return true
	}
	u.User = nil
	return base != "" && strings.EqualFold(u.String(), base)
}

// errorIngestKey is the app's current key, or "" when it has none.
func (rt *Router) errorIngestKey(ctx context.Context, name string) (string, error) {
	found, err := rt.secrets.Exists(ctx, errorIngestSecretsKey(name), errorIngestSecretName)
	if err != nil || !found {
		return "", err
	}
	return rt.secrets.Resolve(ctx, errorIngestSecretsKey(name), errorIngestSecretName)
}

// errorTrackingWriteBase is the address stored on an app. It comes from configuration, never from the
// request Host, and is "" when no dashboard address is set.
func (rt *Router) errorTrackingWriteBase(ctx context.Context) (string, error) {
	base, err := rt.controlPlaneBaseURL(ctx)
	if errors.Is(err, errNoPrimaryDomain) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return base + "/api/v1/sentry/" + sentryProjectID, nil
}

// errorTrackingEnvState says who owns the app's SENTRY_DSN. An unreadable value counts as the user's.
func (rt *Router) errorTrackingEnvState(r *http.Request, svc store.DesiredService, base, key string) (state string, plain bool, err error) {
	keys, err := rt.userEnvKeys(r.Context(), svc)
	if err != nil {
		return "", false, err
	}
	if !keys[sentryDSNKey] {
		return errorTrackingWillAdd, false, nil
	}
	if v, ok := svc.Env[sentryDSNKey]; ok {
		if dsnIsOurs(v, base, key) {
			return errorTrackingUpdates, true, nil
		}
		return errorTrackingUserSet, true, nil
	}
	if err := secrets.AppNamespace(svc.Name); err != nil {
		return "", false, err
	}
	v, err := rt.secrets.Resolve(r.Context(), svc.Name, sentryDSNKey)
	if err == nil && dsnIsOurs(v, base, key) {
		return errorTrackingUpdates, false, nil
	}
	return errorTrackingUserSet, false, nil
}

func (rt *Router) dropErrorIngestKey(ctx context.Context, name string) error {
	d, ok := rt.secrets.(interface {
		DeleteAll(ctx context.Context, serviceName string) error
	})
	if !ok {
		return nil
	}
	return d.DeleteAll(ctx, errorIngestSecretsKey(name))
}

// handleApplyErrorTracking sets or removes SENTRY_DSN on the app and redeploys it.
func (rt *Router) handleApplyErrorTracking(w http.ResponseWriter, r *http.Request) {
	name, ok := rt.requireAppForErrors(w, r)
	if !ok {
		return
	}
	req, decoded := decodeJSON[errorTrackingApplyRequest](w, r, 1024, decodeAllowEmpty())
	if !decoded {
		return
	}
	env, okEnv := rt.apps.(envApplyStore)
	if rt.secrets == nil || rt.errTrack.store == nil || !okEnv {
		writeError(w, http.StatusNotImplemented, "error tracking needs a master key and the telemetry store")
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: error tracking apply: load app", err, slog.String("name", name))
		return
	}
	base, err := rt.errorTrackingWriteBase(r.Context())
	if err != nil {
		rt.internalError(w, "api: error tracking apply: base url", err, slog.String("name", name))
		return
	}
	if base == "" && !req.Remove {
		writeError(w, http.StatusConflict, "set the dashboard domain first: the app needs a real address to send errors to")
		return
	}
	key, err := rt.errorIngestKey(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: error tracking apply: read key", err, slog.String("name", name))
		return
	}
	state, plain, err := rt.errorTrackingEnvState(r, *svc, base, key)
	if err != nil {
		rt.internalError(w, "api: error tracking apply: read env", err, slog.String("name", name))
		return
	}
	out := errorTrackingApplyResource{Enabled: key != "", Key: sentryDSNKey, State: state, Redeploy: svc.Image != ""}
	if req.Remove {
		switch state {
		case errorTrackingUpdates:
			out.State = errorTrackingWillRemove
		case errorTrackingWillAdd:
			out.State, out.Redeploy = errorTrackingNothingApplied, false
		default:
			out.Redeploy = false
		}
	}
	if req.Preview {
		writeJSON(w, http.StatusOK, out)
		return
	}
	if !req.Remove && state == errorTrackingUserSet && !req.Overwrite {
		writeCodedError(w, http.StatusConflict, errCodeErrorTrackingHasDSN, "the app already has a different SENTRY_DSN; send overwrite to replace it")
		return
	}

	call := &traceSwitchCall{rt: rt, w: w, r: r, name: name, env: env}
	change := envApplyRequest{}
	saveKey := func() error { return nil }
	writesEnv := !req.Remove || state == errorTrackingUpdates
	if writesEnv && (!call.mayDeploy() || !call.preflightRedeploy(*svc, req.Confirm)) {
		return
	}
	switch {
	case !req.Remove:
		// A key in use is kept, so the running app never sends with one that stopped working.
		tok := key
		if tok == "" {
			if tok, err = newTraceToken(name); err != nil {
				rt.internalError(w, "api: error tracking apply: generate key", err)
				return
			}
			saveKey = func() error {
				return rt.secrets.SetValueGuarded(r.Context(), errorIngestSecretsKey(name), errorIngestSecretName, tok, true)
			}
		}
		change.SecretSet = map[string]string{sentryDSNKey: strings.Replace(base, "://", "://"+tok+"@", 1)}
		if plain {
			change.Unset = []string{sentryDSNKey}
		}
	case writesEnv && plain:
		change.Unset = []string{sentryDSNKey}
	case writesEnv:
		change.SecretDelete = []string{sentryDSNKey}
	}
	if writesEnv && !call.applyEnv(*svc, change, saveKey) {
		return
	}
	if req.Remove {
		if err := rt.dropErrorIngestKey(r.Context(), name); err != nil {
			rt.internalError(w, "api: error tracking apply: delete key", err, slog.String("name", name))
			return
		}
	}
	rt.errTrack.keys.drop(name)
	out.Enabled, out.Applied = !req.Remove, true
	if writesEnv {
		redeploy, refused, err := call.redeploy(req.Confirm)
		if err != nil {
			rt.internalError(w, "api: error tracking apply: redeploy", err, slog.String("name", name))
			return
		}
		if refused != nil {
			relayBuffered(w, refused)
			return
		}
		out.Deploy = redeploy
	}
	writeJSON(w, http.StatusOK, out)
}
