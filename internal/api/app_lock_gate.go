package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

// appLockRoutes are the write routes a protected app refuses before their handler runs. Handlers with
// a dry run, or that act on another name than the path, check the lock themselves.
var appLockRoutes = map[string]bool{
	"PUT /api/v1/apps/{name}/credential-brokers":                true,
	"DELETE /api/v1/apps/{name}/credential-brokers/{route}":     true,
	"POST /api/v1/apps/{name}/apply-pending":                    true,
	"POST /api/v1/apps/{name}/builds/{id}/retry":                true,
	"POST /api/v1/apps/{name}/processes/release/retry":          true,
	"PUT /api/v1/apps/{name}/rollout":                           true,
	"DELETE /api/v1/apps/{name}/rollout":                        true,
	"POST /api/v1/apps/{name}/split":                            true,
	"PUT /api/v1/apps/{name}/split":                             true,
	"PUT /api/v1/apps/{name}/git-source":                        true,
	"DELETE /api/v1/apps/{name}/git-source":                     true,
	"PUT /api/v1/apps/{name}/git-source/build":                  true,
	"PUT /api/v1/apps/{name}/git-source/deploy-settings":        true,
	"PUT /api/v1/apps/{name}/build-settings":                    true,
	"POST /api/v1/apps/{name}/platform-fix":                     true,
	"PUT /api/v1/apps/{name}/archive-source":                    true,
	"DELETE /api/v1/apps/{name}/archive-source":                 true,
	"POST /api/v1/apps/{name}/archive-source/deploy":            true,
	"POST /api/v1/functions/{name}/rollback":                    true,
	"PUT /api/v1/functions/{name}/settings":                     true,
	"PUT /api/v1/functions/{name}/route":                        true,
	"DELETE /api/v1/functions/{name}/route":                     true,
	"PATCH /api/v1/static-sites/{name}/settings":                true,
	"PUT /api/v1/static-sites/{name}/preset":                    true,
	"PUT /api/v1/static-sites/{name}/rules":                     true,
	"POST /api/v1/static-sites/{name}/domains":                  true,
	"PUT /api/v1/apps/{name}/restart-schedule":                  true,
	"PUT /api/v1/apps/{name}/schedule":                          true,
	"PUT /api/v1/apps/{name}/processes/{process}":               true,
	"PUT /api/v1/apps/{name}/autoscale":                         true,
	"DELETE /api/v1/apps/{name}/autoscale":                      true,
	"PUT /api/v1/apps/{name}/sleep":                             true,
	"POST /api/v1/apps/{name}/sleep/now":                        true,
	"PUT /api/v1/apps/{name}/warm":                              true,
	"PUT /api/v1/apps/{name}/start-after":                       true,
	"PUT /api/v1/apps/{name}/placement":                         true,
	"PUT /api/v1/apps/{name}/node":                              true,
	"PUT /api/v1/apps/{name}/pool":                              true,
	"PUT /api/v1/apps/{name}/project":                           true,
	"POST /api/v1/apps/{name}/move-with-volumes":                true,
	"PUT /api/v1/apps/{name}/secrets/{key}":                     true,
	"DELETE /api/v1/apps/{name}/secrets/{key}":                  true,
	"POST /api/v1/apps/{name}/secrets/{key}/rotate":             true,
	"POST /api/v1/apps/{name}/secrets/{key}/rotation/rotate":    true,
	"POST /api/v1/apps/{name}/secrets/{key}/build-time":         true,
	"PUT /api/v1/apps/{name}/secrets/{key}/delivery":            true,
	"POST /api/v1/apps/{name}/env/{key}/convert-to-secret":      true,
	"POST /api/v1/apps/{name}/env/check/fix":                    true,
	"PUT /api/v1/apps/{name}/vault-env/{key}":                   true,
	"DELETE /api/v1/apps/{name}/vault-env/{key}":                true,
	"PUT /api/v1/apps/{name}/files":                             true,
	"DELETE /api/v1/apps/{name}/files":                          true,
	"PUT /api/v1/apps/{name}/database":                          true,
	"DELETE /api/v1/apps/{name}/database":                       true,
	"DELETE /api/v1/apps/{name}/connections/{env_var}":          true,
	"POST /api/v1/apps/{name}/bindings":                         true,
	"DELETE /api/v1/apps/{name}/bindings/{id}":                  true,
	"PUT /api/v1/apps/{name}/buckets/{id}":                      true,
	"DELETE /api/v1/apps/{name}/buckets/{id}":                   true,
	"POST /api/v1/apps/{name}/streams":                          true,
	"DELETE /api/v1/apps/{name}/streams/{id}":                   true,
	"POST /api/v1/apps/{name}/models":                           true,
	"DELETE /api/v1/apps/{name}/models/{model}":                 true,
	"POST /api/v1/apps/{name}/integrations":                     true,
	"DELETE /api/v1/apps/{name}/integrations/{id}":              true,
	"PUT /api/v1/apps/{name}/email":                             true,
	"DELETE /api/v1/apps/{name}/email":                          true,
	"POST /api/v1/apps/{name}/tracing":                          true,
	"DELETE /api/v1/apps/{name}/tracing":                        true,
	"POST /api/v1/apps/{name}/error-tracking":                   true,
	"DELETE /api/v1/apps/{name}/error-tracking":                 true,
	"PUT /api/v1/apps/{name}/volumes":                           true,
	"PUT /api/v1/apps/{name}/shares":                            true,
	"PUT /api/v1/apps/{name}/storage":                           true,
	"DELETE /api/v1/apps/{name}/storage":                        true,
	"PUT /api/v1/apps/{name}/volumes/{volume}/files/content":    true,
	"DELETE /api/v1/apps/{name}/volumes/{volume}/files/content": true,
	"POST /api/v1/apps/{name}/volumes/{volume}/import":          true,
	"PUT /api/v1/apps/{name}/health":                            true,
	"DELETE /api/v1/apps/{name}/health":                         true,
	"PUT /api/v1/apps/{name}/egress-policy":                     true,
	"DELETE /api/v1/apps/{name}/egress-policy":                  true,
	"PUT /api/v1/apps/{name}/exposure":                          true,
	"PUT /api/v1/apps/{name}/identity":                          true,
	"PATCH /api/v1/apps/{name}/domains":                         true,
	"PUT /api/v1/apps/{name}/auto-host":                         true,
	"PUT /api/v1/apps/{name}/loadbalancer":                      true,
	"DELETE /api/v1/apps/{name}/loadbalancer":                   true,
	"POST /api/v1/apps/{name}/loadbalancer/import":              true,
}

// refuseLockedAppRoute runs after authorization, so a caller without access learns nothing about the lock.
func (rt *Router) refuseLockedAppRoute(w http.ResponseWriter, r *http.Request, resource string) bool {
	// ref: 3fe2538cc709
	name, isApp := strings.CutPrefix(resource, "app:")
	return isApp && appLockRoutes[r.Pattern] && rt.refuseIfProtected(w, r, name)
}

// appLock is the lock on one app, or nil. A store without protection has nothing locked.
func (rt *Router) appLock(ctx context.Context, app string) (*store.AppProtection, error) {
	st, ok := rt.apps.(appProtectionStore)
	if !ok {
		return nil, nil
	}
	return st.GetAppProtection(ctx, app)
}

// appLockedError stops a change of a protected app below the handlers, where the lock is checked last.
type appLockedError struct{ app, reason string }

func (e *appLockedError) Error() string {
	if e.reason == store.KeepFilesHeldReason {
		return e.reason
	}
	return e.reason + "; unprotect it first (CLI: apps unprotect " + e.app + ")"
}

func (rt *Router) appLockError(ctx context.Context, app string) error {
	if why := rt.appProtectedReason(ctx, app); why != "" {
		return &appLockedError{app: app, reason: why}
	}
	return nil
}

// attemptLockError is appLockError for a waiting deploy; putting back a lost image is no change.
func (rt *Router) attemptLockError(ctx context.Context, a store.DeployAttempt) error {
	if deploy.IsLostImageRebuild(a) {
		return nil
	}
	return rt.appLockError(ctx, a.ServiceName)
}

func appLockRefusal(err error) (string, bool) {
	var locked *appLockedError
	if !errors.As(err, &locked) {
		return "", false
	}
	return locked.Error(), true
}

// lockedPushRefusal answers an unattended deploy of a protected app. It refuses instead of holding, so an
// unprotect never replays old pushes; an unreadable lock keeps the retry prefix the callers know.
func (rt *Router) lockedPushRefusal(ctx context.Context, app string) (string, bool) {
	why := rt.appProtectedReason(ctx, app)
	switch why {
	case "":
		return "", false
	case deploy.AppLockUnreadable:
		rt.logger.Error("api: check app protection failed, deploy refused", slog.String("name", app))
		return freezeCheckFailedPrefix + " the app protection is unreadable and the deploy was not started\n", true
	}
	rt.noteLockSkip(ctx, app, "Automatic deploy refused", why)
	if why == store.KeepFilesHeldReason {
		return "refused: " + why + "\n", true
	}
	return "refused: " + why + ", unprotect it and deploy again\n", true
}

// noteLockSkip puts an unattended change the lock stopped on the app's timeline.
func (rt *Router) noteLockSkip(ctx context.Context, app, title, why string) {
	events := rt.appEvents()
	if events == nil {
		return
	}
	e := store.AppEvent{AppName: app, Kind: store.AppEventConfigChange, Actor: appEventActorSystem, Title: title, Detail: why}
	if err := events.AddAppEvent(ctx, e); err != nil {
		rt.logger.Error("api: record protected app event failed", slog.String("error", err.Error()), slog.String("name", app))
	}
}

// bulkLockedActions are the bulk actions with no lock check of their own.
var bulkLockedActions = map[string]bool{
	bulkActionRedeploy: true, bulkActionScale: true, bulkActionSetEnvironment: true, bulkActionMoveToProject: true,
	bulkActionSetEnv: true, bulkActionSetMemory: true, bulkActionSetCPU: true,
	bulkActionUpdateImage: true,
}
