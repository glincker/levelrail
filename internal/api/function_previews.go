package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/functions"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// setupFunctionPreview makes the preview of a function behave as one: it holds
// the waking request, takes the same limits and gets its own empty KV store.
func (rt *Router) setupFunctionPreview(ctx context.Context, appName, previewName string) []string {
	// ref: 54a5253384e9
	if rt.appSleep == nil {
		return nil
	}
	sleep, err := rt.appSleep.GetAppSleep(ctx, appName)
	if err != nil || !sleep.HoldRequests || sleep.IdleMinutes <= 0 {
		return nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, previewName)
	if err != nil {
		return nil
	}
	var notes []string
	now := time.Now().UTC()
	err = rt.appSleep.SetAppSleepIdle(ctx, previewName, sleep.IdleMinutes, now)
	if err == nil {
		err = rt.appSleep.SetAppSleepHold(ctx, previewName, true, now)
	}
	if err != nil {
		rt.logger.Warn("api: function preview: sleep setup failed", slog.String("error", err.Error()), slog.String("preview_app", previewName))
		notes = append(notes, "requests are not held while this function preview wakes")
	}
	if st := rt.functionSettingsStore(); st != nil {
		s := rt.loadFunctionSettings(ctx, appName)
		s.ServiceName = previewName
		if err := st.SetFunctionSettings(ctx, s, now); err != nil {
			rt.logger.Warn("api: function preview: copy limits failed", slog.String("error", err.Error()), slog.String("preview_app", previewName))
		}
	}
	notes = append(notes, rt.copyFunctionPreviewSchedules(ctx, appName, previewName)...)
	return append(notes, rt.isolateFunctionPreviewKV(ctx, appName, *svc)...)
}

// copyFunctionPreviewSchedules copies the schedules paused, so a preview never runs them unasked.
// A preview that already has tasks is left alone: setup runs again on every redeploy.
func (rt *Router) copyFunctionPreviewSchedules(ctx context.Context, appName, previewName string) []string {
	if rt.scheduledTasks == nil {
		return nil
	}
	have, err := rt.scheduledTasks.ListScheduledTasksForService(ctx, previewName)
	if err == nil && len(have) == 0 {
		err = rt.copyScheduledTasks(ctx, appName, previewName, true)
	}
	if err != nil {
		rt.logger.Warn("api: function preview: copy schedules failed", slog.String("error", err.Error()), slog.String("preview_app", previewName))
		return []string{"the schedules of this function preview could not be copied"}
	}
	return nil
}

// isolateFunctionPreviewKV never lets a preview read or write the live store.
func (rt *Router) isolateFunctionPreviewKV(ctx context.Context, appName string, svc store.DesiredService) []string {
	kv := rt.functionKV()
	if kv == nil {
		return nil
	}
	enabled, err := kv.HasFunctionKVToken(ctx, appName)
	if err == nil && !enabled {
		return nil
	}
	defer lockAppName(svc.Name)()
	kvURL := ""
	if live, lerr := rt.apps.GetDesiredService(ctx, appName); err == nil && lerr == nil && rt.secrets != nil {
		var token string
		terr := secrets.AppNamespace(svc.Name)
		if terr == nil {
			token, terr = kv.RotateFunctionKVToken(ctx, svc.Name, time.Now())
		}
		if terr == nil {
			terr = rt.secrets.SetValueGuarded(ctx, svc.Name, functions.KVTokenEnv, token, true)
		}
		if terr == nil {
			_, terr = rt.declareSecretEnv(ctx, svc.Name, functions.KVTokenEnv, true)
		}
		if terr == nil {
			kvURL = live.Env[functions.KVURLEnv]
		} else {
			rt.logger.Warn("api: function preview: kv setup failed", slog.String("error", terr.Error()), slog.String("preview_app", svc.Name))
		}
	}
	fresh, err := rt.apps.GetDesiredService(ctx, svc.Name)
	if err == nil {
		next := *fresh
		next.Env = functions.PreviewEnv(fresh.Env, kvURL)
		_, err = rt.saveOwned(ctx, next, func(f store.DesiredService) store.DesiredService {
			f.Env = functions.PreviewEnv(f.Env, kvURL)
			return f
		})
	}
	if err == nil {
		err = rt.apps.RestartService(ctx, svc.Name)
	}
	if err != nil {
		rt.logger.Warn("api: function preview: save env failed", slog.String("error", err.Error()), slog.String("preview_app", svc.Name))
		return []string{"the key-value store of this function preview could not be set up"}
	}
	rt.nudgeReconciler()
	if kvURL == "" {
		return []string{"this function preview has no key-value store"}
	}
	return []string{"this function preview has its own empty key-value store"}
}

// removeFunctionPreviewSchedules drops a closed preview's scheduled tasks.
func (rt *Router) removeFunctionPreviewSchedules(ctx context.Context, previewName string) []string {
	if rt.scheduledTasks == nil {
		return nil
	}
	tasks, err := rt.scheduledTasks.ListScheduledTasksForService(ctx, previewName)
	for _, t := range tasks {
		if derr := rt.scheduledTasks.DeleteScheduledTask(ctx, t.ID); derr != nil && !errors.Is(derr, store.ErrScheduledTaskNotFound) {
			err = derr
		}
	}
	if err != nil {
		rt.logger.Warn("api: function preview: remove schedules failed", slog.String("error", err.Error()), slog.String("preview_app", previewName))
		return []string{previewName + ":schedules"}
	}
	return nil
}

// removeFunctionPreviewKV drops a closed preview's store. A preview without one is a no-op.
func (rt *Router) removeFunctionPreviewKV(ctx context.Context, previewName string) []string {
	kv, ok := rt.functionKV().(interface {
		DeleteFunctionKV(ctx context.Context, namespace string) error
	})
	if !ok {
		return nil
	}
	if err := kv.DeleteFunctionKV(ctx, previewName); err != nil {
		rt.logger.Warn("api: function preview: remove kv failed", slog.String("error", err.Error()), slog.String("preview_app", previewName))
		return []string{previewName + ":kv"}
	}
	return nil
}

type functionPreviewResource struct {
	PRNumber int    `json:"pr_number"`
	Function string `json:"function"`
	Branch   string `json:"branch"`
	Status   string `json:"status"`
	URL      string `json:"url,omitempty"`
	OwnKV    bool   `json:"own_kv"`
}

// handleListFunctionPreviews lists a function's pull request previews.
func (rt *Router) handleListFunctionPreviews(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	svc, _, ok := rt.loadFunction(w, r)
	if !ok {
		return
	}
	previews, err := rt.previewEnvironments.ListPreviewEnvironmentsByApp(ctx, svc.Name)
	if err != nil {
		rt.internalError(w, "api: list function previews failed", err, slog.String("function", svc.Name))
		return
	}
	out := make([]functionPreviewResource, 0, len(previews))
	for _, p := range previews {
		item := functionPreviewResource{PRNumber: p.PRNumber, Function: p.PreviewAppID, Branch: p.Branch, Status: p.Status}
		if p.Domain != "" {
			item.URL = rt.publicHTTPSURL(ctx, p.Domain)
		}
		if kv := rt.functionKV(); kv != nil {
			item.OwnKV, _ = kv.HasFunctionKVToken(ctx, p.PreviewAppID)
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, out)
}
