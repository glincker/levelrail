package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

// Categories a soft delete destroys and an undo cannot bring back.
const (
	undoGitSource    = "git_source"
	undoLogDrain     = "log_drain"
	undoIntegrations = "integrations"
	undoBuildHooks   = "build_hooks"
	// undoBranchDatabases is the data of the app's branch deploys, which go with the app.
	undoBranchDatabases = "branch_databases"
	// undoChatCommands is the chat conversations allowed to ask about the app.
	undoChatCommands = "chat_commands"
	// The next three only go when the delete asked for their cleanup.
	undoAlertRules  = "alert_rules"
	undoStatusEntry = "status_page_entry"
	undoMonitors    = "uptime_monitors"

	// undoNeedsLabel tells the attention feed what a restored app lost. Display only: anyone who can edit the app can set it.
	undoNeedsLabel = "restore-needs-attention"
	// undoRemoveDNSLabel is what older undo entries carried; it is stripped on restore and never acted on.
	undoRemoveDNSLabel = "remove-dns-on-expiry"

	kindRestoreNeeds = "restore_needs_attention"
)

type restoreAttentionItem struct {
	Category string `json:"category"`
	Fix      string `json:"fix"`
}

// undoLostCategories lists the categories this app has rows for and a soft delete will not park.
func (rt *Router) undoLostCategories(ctx context.Context, svc store.DesiredService) []string {
	var out []string
	if rt.gitSources != nil {
		if _, err := rt.gitSources.GetGitSource(ctx, svc.Name); err == nil {
			out = append(out, undoGitSource)
		}
	}
	if svc.LogDrain != nil {
		out = append(out, undoLogDrain)
	}
	if rt.appIntegrations != nil {
		if rows, err := rt.appIntegrations.ListAppIntegrationsForService(ctx, svc.Name); err == nil && len(rows) > 0 {
			out = append(out, undoIntegrations)
		}
	}
	if rt.buildHooks != nil {
		if rows, err := rt.buildHooks.ListBuildHooks(ctx, svc.Name); err == nil && len(rows) > 0 {
			out = append(out, undoBuildHooks)
		}
	}
	if rt.deleteDropsBranchDatabases(ctx, svc) {
		out = append(out, undoBranchDatabases)
	}
	if rt.hasAppChatGrants(ctx, svc.Name) {
		out = append(out, undoChatCommands)
	}
	return out
}

// deleteDropsBranchDatabases also covers a multi-service app, whose branch deploys go with its last service.
func (rt *Router) deleteDropsBranchDatabases(ctx context.Context, svc store.DesiredService) bool {
	if rt.hasBranchDatabases(ctx, svc.Name) {
		return true
	}
	if svc.AppID == "" || rt.appGroups == nil {
		return false
	}
	group, err := rt.appGroupName(ctx, svc.AppID)
	if err != nil {
		rt.logger.Warn("api: delete app: load app group failed", slog.String("error", err.Error()), slog.String("app_id", svc.AppID))
		return true
	}
	if group == "" || group == svc.Name {
		return false
	}
	members, err := rt.appGroups.ListServicesByApp(ctx, svc.AppID)
	return err == nil && len(members) <= 1 && rt.hasBranchDatabases(ctx, group)
}

func (rt *Router) hasBranchDatabases(ctx context.Context, app string) bool {
	if rt.branchDeploys == nil || rt.previewEnvironments == nil {
		return false
	}
	rows, err := rt.branchDeploys.ListBranchDeploysByApp(ctx, app)
	if err != nil {
		rt.logger.Warn("api: list branch deploys failed", slog.String("error", err.Error()), slog.String("name", app))
		return false
	}
	for _, b := range rows {
		if dbs, err := rt.previewEnvironments.ListPreviewEphemeralDatabasesByPreview(ctx, b.ID); err == nil && len(dbs) > 0 {
			return true
		}
	}
	return false
}

// appUndoMarks is what a delete decided for its undo entry. It is kept beside the app record, never in
// its labels, because labels are the app owner's to write.
type appUndoMarks struct {
	Needs []string `json:"needs,omitempty"`
	// RemoveDNS records that the delete opted in to DNS cleanup when the undo window ends.
	RemoveDNS      bool                  `json:"remove_dns,omitempty"`
	FirewallRules  []store.FirewallRule  `json:"firewall_rules,omitempty"`
	FunctionRoutes []parkedFunctionRoute `json:"function_routes,omitempty"`
	// Sleep holds the sleep and function mode settings, which the delete drops with the app.
	Sleep *store.AppSleep `json:"sleep,omitempty"`
	// EnvSettings holds the variable protection, whose row cascades with the app.
	EnvSettings *store.AppEnvSettings `json:"env_settings,omitempty"`
}

// appUndoSnapshot is the snapshot of a deleted app; the store clears undo.remove_dns by name after a restore.
type appUndoSnapshot struct {
	store.DesiredService
	Undo appUndoMarks `json:"undo"`
}

func readAppUndo(snapshot string) (appUndoSnapshot, error) {
	var snap appUndoSnapshot
	if err := json.Unmarshal([]byte(snapshot), &snap); err != nil {
		return appUndoSnapshot{}, fmt.Errorf("read undo snapshot: %w", err)
	}
	return snap, nil
}

// dnsChoiceOnlyInLabel reports an older entry, written without undo marks, whose label asked for DNS cleanup.
func (s appUndoSnapshot) dnsChoiceOnlyInLabel(raw string) bool {
	var keys struct {
		Undo json.RawMessage `json:"undo"`
	}
	return s.Labels[undoRemoveDNSLabel] == "true" && json.Unmarshal([]byte(raw), &keys) == nil && keys.Undo == nil
}

// needs lists the lost categories; an older entry only has them in the label.
func (s appUndoSnapshot) needs() []string {
	if len(s.Undo.Needs) > 0 {
		return s.Undo.Needs
	}
	return splitUndoLabel(s.Labels[undoNeedsLabel])
}

// undoCategoriesFromSnapshot reads the categories recorded at delete time.
func undoCategoriesFromSnapshot(snapshot string) []string {
	snap, err := readAppUndo(snapshot)
	if err != nil {
		return nil
	}
	return snap.needs()
}

func splitUndoLabel(v string) []string {
	if v == "" {
		return nil
	}
	return strings.Split(v, ".")
}

func (rt *Router) undoFixCommand(category, app string) string {
	cli := rt.cliName()
	switch category {
	case undoGitSource:
		// The token and webhook secret went with the delete, so only a new connect can rebuild from git.
		return cli + " apps git-source set " + app + " --repo <repo-url> --deploy"
	case undoLogDrain:
		return cli + " apps log-drain set " + app
	case undoIntegrations:
		return cli + " apps integrations attach " + app
	case undoBuildHooks:
		return cli + " apps build-hooks create " + app
	case undoBranchDatabases:
		// The next push of a branch creates its database again; this shows which branches qualify.
		return cli + " apps branch-deploys list " + app
	case undoChatCommands:
		return cli + " channels commands <channel-id>"
	case undoAlertRules:
		return cli + " apps alerts create " + app
	case undoStatusEntry:
		return cli + " status-page components add"
	case undoMonitors:
		return cli + " monitors create"
	}
	return ""
}

func (rt *Router) restoreAttentionItems(app string, categories []string) []restoreAttentionItem {
	out := make([]restoreAttentionItem, 0, len(categories))
	for _, c := range categories {
		out = append(out, restoreAttentionItem{Category: c, Fix: rt.undoFixCommand(c, app)})
	}
	return out
}

// undoCategoryMissing reports whether a restored app still lacks what the category stands for.
func (rt *Router) undoCategoryMissing(ctx context.Context, app, category string) bool {
	switch category {
	case undoGitSource:
		if rt.gitSources == nil {
			return false
		}
		_, err := rt.gitSources.GetGitSource(ctx, app)
		return err != nil
	case undoLogDrain:
		if rt.secrets == nil {
			return false
		}
		keys, err := rt.secrets.ListKeys(ctx, store.LogDrainSecretService(app))
		return err == nil && len(keys) == 0
	case undoIntegrations:
		if rt.appIntegrations == nil {
			return false
		}
		rows, err := rt.appIntegrations.ListAppIntegrationsForService(ctx, app)
		return err == nil && len(rows) == 0
	case undoBuildHooks:
		if rt.buildHooks == nil {
			return false
		}
		rows, err := rt.buildHooks.ListBuildHooks(ctx, app)
		return err == nil && len(rows) == 0
	case undoBranchDatabases:
		if rt.branchDeploys == nil {
			return false
		}
		cfg, err := rt.branchDeploys.GetBranchDeploySettings(ctx, app)
		return err == nil && cfg.DatabaseStrategy != store.PreviewDatabaseStrategyNone && !rt.hasBranchDatabases(ctx, app)
	case undoChatCommands:
		_, had, err := rt.chatGrantsWithout(ctx, app)
		return err == nil && !had
	case undoAlertRules, undoStatusEntry, undoMonitors:
		return rt.removalCategoryMissing(ctx, app, category)
	}
	return false
}

// restoreNeedsAttentionItems raises one feed item per category a restored app still lacks.
func (rt *Router) restoreNeedsAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	apps, err := rt.serviceLabelHeads(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list app labels failed", slog.String("error", err.Error()))
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, svc := range apps {
		if !canSee(svc.Name) {
			continue
		}
		for _, c := range splitUndoLabel(svc.Labels[undoNeedsLabel]) {
			if !rt.undoCategoryMissing(ctx, svc.Name, c) {
				continue
			}
			subject := svc.Name + "/" + c
			it := feedItem(attention.Warning, kindRestoreNeeds, subject, "Not restored by undo: "+c, map[string]string{"app": svc.Name, "category": c})
			it.Title = svc.Name + " lost its " + strings.ReplaceAll(c, "_", " ") + " when it was deleted"
			it.Action = rt.undoFixCommand(c, svc.Name)
			it.Link = "/apps/" + svc.Name
			it.Class = attention.ClassRecommendation
			items = append(items, it)
		}
	}
	return items
}
