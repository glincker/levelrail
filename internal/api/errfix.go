package api

import (
	"net/http"
	"strings"
)

// errorGuide is the fix id and one line next step a typed error carries.
// An empty code keeps the status-derived code so existing clients still branch on it.
type errorGuide struct {
	code, fixID, next string
}

func (g errorGuide) fix() *errorFix {
	return &errorFix{ID: g.fixID, Label: g.next, Command: fixCommands[g.fixID]}
}

// fixCommands are the CLI commands for a fix id; fixes without one are dashboard only.
var fixCommands = map[string]string{
	"apps.list":           "levelrail-cli apps list",
	"databases.list":      "levelrail-cli databases list",
	"nodes.list":          "levelrail-cli nodes list",
	"registries.list":     "levelrail-cli registry-credentials list",
	"backups.list":        "levelrail-cli backups list-all",
	"backups.targets":     "levelrail-cli backup-targets list",
	"restores.wait":       "levelrail-cli backups restores <database>",
	"upgrade.wait":        "levelrail-cli upgrade status",
	"pitr.enable":         "levelrail-cli pitr enable <database>",
	"settings.master_key": "levelrail-cli doctor",
	"features.enable":     "levelrail-cli doctor",
	"apps.connect_git":    "levelrail-cli apps git-source set <app> --repo-url <url>",
	"projects.list":       "levelrail-cli projects list",
	"environments.list":   "levelrail-cli apps environments list <project>",
	"deploys.list":        "levelrail-cli apps deploys list <app>",
}

var (
	masterKeyGuide = errorGuide{errCodeMasterKeyMissing, "settings.master_key", "Set the control plane master key, restart it, then retry."}
	featureGuide   = errorGuide{"", "features.enable", "Open Doctor in the dashboard to see what is missing, turn the feature on, then retry."}
)

// guideFor matches an exact message first, then the not-configured family.
func guideFor(status int, msg string) (errorGuide, bool) {
	if g, ok := messageGuides[msg]; ok {
		return g, true
	}
	if status != http.StatusNotImplemented && status != http.StatusServiceUnavailable {
		return errorGuide{}, false
	}
	if strings.Contains(msg, "master key") || strings.Contains(msg, "APP_MASTER_KEY") {
		return masterKeyGuide, true
	}
	if strings.Contains(msg, "not configured") || strings.Contains(msg, "not enabled") {
		return featureGuide, true
	}
	return errorGuide{}, false
}

// messageGuides types the most hit plain messages in one place instead of at each call site.
var messageGuides = map[string]errorGuide{
	"app not found":                            {errCodeAppNotFound, "apps.list", "List your apps to find the exact name, then retry."},
	"database not found":                       {errCodeDatabaseNotFound, "databases.list", "List your databases to find the exact name, then retry."},
	"node not found":                           {errCodeNodeNotFound, "nodes.list", "List the nodes to find the exact id or name, then retry."},
	"an app with this name already exists":     {errCodeAppNameTaken, "apps.rename", "Choose another app name, or open the existing app instead."},
	"a database with this name already exists": {errCodeDatabaseNameTaken, "databases.rename", "Choose another database name, or open the existing one instead."},
	"a deploy for this app is already running": {errCodeDeployInProgress, "deploys.wait", "Wait for the running deploy to finish or cancel it, then deploy again."},
	"secrets are not configured on this control plane (no master key set)":                        {errCodeMasterKeyMissing, "settings.master_key", "Set the control plane master key, restart it, then retry."},
	"no git source connected for this app":                                                        {errCodeGitSourceMissing, "apps.connect_git", "Connect a git source to the app, then retry."},
	"registry credential not found":                                                               {errCodeRegistryCredGone, "registries.list", "List registry credentials and use one of the names shown."},
	"backup not found":                                                                            {errCodeBackupNotFound, "backups.list", "List the backups and pick an id that is still listed."},
	"port must be between 1 and 65535":                                                            {errCodePortInvalid, "ports.fix", "Use a port number from 1 to 65535."},
	"bucket quota exceeded":                                                                       {"", "quota.raise", "Delete objects or raise the bucket quota, then upload again."},
	"telemetry is not configured on this control plane":                                           {errCodeTelemetryNotConfig, "settings.telemetry", "Turn telemetry storage on in the control plane settings, then retry."},
	"request body too large":                                                                      {"", "request.shrink", "Send a smaller body, or split the upload into several requests."},
	"too many failed attempts, try again later":                                                   {"", "request.wait", "Wait a few minutes before trying again."},
	"too many attempts, try again later":                                                          {"", "request.wait", "Wait a few minutes before trying again."},
	"project not found":                                                                           {"", "projects.list", "Open Projects and pick one that is still listed, then retry."},
	"environment not found":                                                                       {"", "environments.list", "List the project environments and pick one that still exists."},
	"backup target not found":                                                                     {"", "backups.targets", "List the backup targets, or add one, then pick it again."},
	"deploy attempt not found":                                                                    {"", "deploys.list", "List the deploys for this app and pick one that is still there."},
	"restores are not configured on this control plane (no master key set)":                       {"", "settings.master_key", "Set the control plane master key, restart it, then retry."},
	"git sources are not configured on this control plane (no master key set)":                    {"", "settings.master_key", "Set the control plane master key, restart it, then retry."},
	"backups are not configured on this control plane (no master key set)":                        {"", "settings.master_key", "Set the control plane master key, restart it, then retry."},
	"email settings are not configured on this control plane (no master key set)":                 {"", "settings.master_key", "Set the control plane master key, restart it, then retry."},
	"the github app connection requires a master key to be configured on this control plane":      {"", "settings.master_key", "Set the control plane master key, restart it, then retry."},
	"another restore of this database is already running":                                         {"", "restores.wait", "Wait for the running restore to finish, then retry. The database Backups tab shows progress."},
	"the upgrade is still running":                                                                {"", "upgrade.wait", "Wait for the running upgrade to finish, then retry."},
	"point-in-time restore is not enabled for this database":                                      {"", "pitr.enable", "Turn on point-in-time restore for this database, then retry."},
	"cloud account is disabled":                                                                   {"", "cloud.enable", "Turn the cloud account back on, then retry."},
	"a policy with this name already exists":                                                      {"", "policies.rename", "Choose another policy name, or edit the existing policy."},
	"a scheduled promotion cannot be edited; cancel it and schedule it again":                     {"", "schedules.recreate", "Cancel the scheduled promotion, then schedule it again."},
	"only a pending scheduled deploy that is not yet due can be edited":                           {"", "schedules.recreate", "Schedule a new deploy, this one can no longer change."},
	"the database is in another project than the app, so its backup is not restored for this app": {"", "databases.list", "Pick a database in the same project as the app."},
	"the newest backup belongs to an earlier database of this name, so it is not restored":        {"", "backups.list", "Take a new backup of this database, then retry."},
	"point-in-time restore cannot be enabled: this database runs on another node and restore only works on the control plane's own node. Use scheduled backups, or move the database to the control plane node first. Nothing was changed": {"", "nodes.list", "Use scheduled backups, or move the database to the control plane node."},
	"invalid request body": {"", "request.body", "Send a JSON body that matches the request shape in the API reference."},
	"invalid JSON body":    {"", "request.body", "Send a JSON body that matches the request shape in the API reference."},
}

// codeGuides gives the classified causes their fix when the classifier left none.
var codeGuides = map[string]errorGuide{
	errCodeDomainTaken:         {fixID: "domains.pick", next: "Pick another domain, or ask a root user to review the claim."},
	errCodeEnvKeyInvalid:       {fixID: "env.rename", next: "Rename the key to letters, digits and underscores, then retry."},
	errCodeInvalidServiceName:  {fixID: "services.rename", next: "Use lowercase letters, digits and dashes for the service name."},
	errCodeNameUnavailable:     {fixID: "names.pick", next: "Choose another name, or list what exists first."},
	errCodeEnvDualHome:         {fixID: "env.pick_one", next: "Keep the key as a plain variable or as a secret, not both."},
	errCodeDatabaseBusy:        {fixID: "request.retry", next: "Wait a few seconds and retry."},
	errCodeRegistryUnreachable: {fixID: "registries.check", next: "Check the registry address and the server network, then retry."},
	errCodeTimeout:             {fixID: "request.retry", next: "Retry once, and check the server load if it repeats."},
	errCodeOverloaded:          {fixID: "request.retry", next: "Wait for the Retry-After seconds and retry, or ask a root user to raise api.expensive_max_inflight."},
	errCodeInternal:            {fixID: "support.request_id", next: "Retry, and if it repeats send the request id to the operator."},
}

func fixForCode(code string) *errorFix {
	// ref: 7b3d7575741a
	if g, ok := codeGuides[code]; ok {
		return g.fix()
	}
	return nil
}
