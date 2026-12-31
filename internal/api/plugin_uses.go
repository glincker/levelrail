package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/pluginuses"
	"github.com/glincker/levelrail/internal/store"
)

func (rt *Router) pluginUseSources() pluginuses.Sources {
	// ref: 0eb0fb516e72
	src := pluginuses.Sources{
		BuiltinProvider: func(id string) bool { return isKnownNodeProvider(id) || id == nodeProviderCustom },
	}
	if rt.notificationChannels != nil {
		src.Channels = rt.notificationChannels.ListNotificationChannels
	}
	if all, ok := rt.alertRules.(interface {
		ListRules(context.Context) ([]alerting.Rule, error)
	}); ok {
		src.Rules = all.ListRules
	}
	if rt.deployNotifyTargets != nil {
		src.DeployTargets = rt.allDeployTargets
	}
	if s, ok := rt.apps.(interface {
		ListAlertRoutes(context.Context) ([]store.AlertRoute, error)
	}); ok {
		src.Routes = s.ListAlertRoutes
	}
	if s, ok := rt.apps.(onCallStore); ok {
		src.OnCall = s.ListOnCallSchedules
	}
	if st := rt.automationStore(); st != nil {
		src.DNSChoice = func(ctx context.Context) (string, error) { return storedDNSPluginChoice(ctx, st) }
	}
	if rt.nodeProvisions != nil {
		src.Servers = rt.nodeProvisions.ListNodeProvisions
	}
	return src
}

// storedDNSPluginChoice reads the setting itself: dnsProviderPluginName is empty with the runtime off and hides errors.
func storedDNSPluginChoice(ctx context.Context, st domainAutomationStore) (string, error) {
	raw, err := st.GetDomainAutomationRaw(ctx)
	if err != nil || raw == "" {
		return "", err
	}
	var o domainAutomationOverride
	if err := json.Unmarshal([]byte(raw), &o); err != nil {
		return "", err
	}
	return o.dnsPluginName(), nil
}

func (rt *Router) allDeployTargets(ctx context.Context) ([]alerting.DeployTarget, error) {
	apps, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, err
	}
	targetsOf, err := rt.deployTargetsByResource(ctx)
	if err != nil {
		return nil, err
	}
	var out []alerting.DeployTarget
	for _, a := range apps {
		targets, err := targetsOf(resourceIDForApp(a.Name))
		if err != nil {
			return nil, err
		}
		out = append(out, targets...)
	}
	return out, nil
}

func (rt *Router) pluginUses(ctx context.Context, rec plugin.Record) pluginuses.Report {
	var panels []string
	man, merr := plugin.ParseManifest([]byte(rec.Manifest))
	if merr == nil {
		for _, p := range man.Contributes.Panels {
			panels = append(panels, p.Title)
		}
	}
	rep := pluginuses.Find(ctx, rec.Name, rec.Kind, panels, rt.pluginUseSources())
	if merr != nil {
		rep.NotChecked = append(rep.NotChecked, pluginuses.SourcePanels)
		rep.Seal()
	}
	return rep
}

// handlePluginUses serves GET /api/v1/plugin-uses/{name}.
func (rt *Router) handlePluginUses(w http.ResponseWriter, r *http.Request) {
	// The list names apps across the whole platform, which an agent token may not be allowed to see.
	if agent, err := rt.callerAgentToken(r); err != nil || agent != nil || rt.callerIsAgent(r) {
		writeError(w, http.StatusForbidden, "agent tokens cannot list what uses a plugin, ask a person to check")
		return
	}
	m, ok := rt.pluginManager(w)
	if !ok {
		return
	}
	rec, err := m.Get(r.Context(), r.PathValue("name"))
	if err != nil {
		rt.writePluginError(w, "uses", err)
		return
	}
	writeJSON(w, http.StatusOK, rt.pluginUses(r.Context(), rec))
}

// confirmPluginUses checks again at the moment of disable or remove, only when the caller asked for it.
func (rt *Router) confirmPluginUses(w http.ResponseWriter, r *http.Request, m *plugin.Manager) bool {
	q := r.URL.Query()
	confirm := q.Get("confirm_uses")
	ifUnused := false
	if v := q.Get("if_unused"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "if_unused must be true or false")
			return false
		}
		ifUnused = b
	}
	if !ifUnused && confirm == "" {
		return true
	}
	rec, err := m.Get(r.Context(), r.PathValue("name"))
	if err != nil {
		if errors.Is(err, plugin.ErrNotFound) {
			writeError(w, http.StatusNotFound, "plugin not found")
			return false
		}
		rt.writePluginError(w, "uses", err)
		return false
	}
	rep := rt.pluginUses(r.Context(), rec)
	if ifUnused && !rep.Unused() {
		writeError(w, http.StatusConflict, "the plugin is in use, or not everything could be checked; see its uses first")
		return false
	}
	if confirm != "" && confirm != rep.Fingerprint {
		writeError(w, http.StatusConflict, "what uses this plugin changed since it was shown, check the list again")
		return false
	}
	return true
}
