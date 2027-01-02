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
	"domains.keys":        "levelrail-cli domains api-keys list <domain>",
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
	"a hook with this name already exists":     {"", "webhooks.name", "Choose another name for the hook."},
	"this hook is disabled":                    {"", "webhooks.enable", "Enable the hook, then send the request again."},
	"the webhook inbox is turned off":          {"", "webhooks.inbox_on", "Turn on the webhook inbox, then retry."},
	"only an accepted request can run again":   {"", "webhooks.replay", "Pick a request that was accepted. Rejected requests cannot run again."},
	"the signing secret cannot be read":        {"", "webhooks.secret", "Save the signing secret of the hook again."},
	"a proxy repository with this name exists": {"", "proxy.repo_name", "Choose another name for the proxy repository."},
	"no rehearsal of this database is running": {"", "databases.rehearsal", "Start an upgrade rehearsal first."},
	"inbox full":                                       {"", "webhooks.inbox_full", "Delete old requests from the inbox, then send this one again."},
	"rule exclusions are not available":                {"", "features.enable", "Open Doctor in the dashboard to see what is missing, then retry."},
	"upstream options are not available":               {"", "features.enable", "Open Doctor in the dashboard to see what is missing, then retry."},
	"keep me signed in is turned off on this instance": {"", "sessions.remember_off", "Ask an admin to turn it on in the sign-in settings, or sign in again when the session ends."},
	"slug is already used":                             {"", "status_page.slug", "Choose another slug for the status page."},
	"move or remove the components of this page first": {"", "status_page.components", "Move or remove the components on this page, then delete it."},
	"a component is already on another page":           {"", "status_page.components", "Remove the component from its current page, then add it here."},
	msgBindMountRun:                                    {"", "access.ask_root", "Ask someone with the root ability to make this change, or remove the host mounts first."},
	"app not found":                                    {errCodeAppNotFound, "apps.list", "List your apps to find the exact name, then retry."},
	"database not found":                               {errCodeDatabaseNotFound, "databases.list", "List your databases to find the exact name, then retry."},
	"node not found":                                   {errCodeNodeNotFound, "nodes.list", "List the nodes to find the exact id or name, then retry."},
	"an app with this name already exists":             {errCodeAppNameTaken, "apps.rename", "Choose another app name, or open the existing app instead."},
	"a database with this name already exists":         {errCodeDatabaseNameTaken, "databases.rename", "Choose another database name, or open the existing one instead."},
	"a deploy for this app is already running":         {errCodeDeployInProgress, "deploys.wait", "Wait for the running deploy to finish or cancel it, then deploy again."},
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
	"point-in-time restore works only on the control plane's own node. Use scheduled backups or move the database there. Nothing was changed":                       {"", "nodes.list", "Use scheduled backups, or move the database to the control plane node."},
	"a backup of this service is running, retry when it finishes":                                                                                                   {"", "backups.wait", "Wait for the running backup to finish, then retry."},
	"a detection is already running for this app":                                                                                                                   {"", "request.retry", "Wait for the running detection to finish, then retry."},
	"only a PostgreSQL backup can be booted against; restore it without boot to check that it restores":                                                             {"", "rehearsals.no_boot", "Start the rehearsal again without boot."},
	"resolve the incident before exporting it as a test case":                                                                                                       {"", "incidents.resolve", "Resolve the incident, then export it."},
	"this app has no port and no command health check, so there is nothing to check after the start":                                                                {"", "health.add_check", "Set the app's port or add a command health check, then retry."},
	"this app has sidecars, so restart the whole app instead":                                                                                                       {"", "apps.restart", "Restart the whole app from its page."},
	"this app is in a protected environment of its current project: move it out of that environment first":                                                          {"", "environments.move", "Move the app to an unprotected environment, then change its project."},
	"this database has masking rules and this control plane cannot apply them, so its data is not booted against":                                                   {"", "rehearsals.no_boot", "Start the rehearsal again without boot."},
	"this delivery is already queued":                                                                                                                               {"", "deliveries.wait", "Wait for the queued delivery, then check its result in the delivery list."},
	"this instance is not running; the platform starts it on its own":                                                                                               {"", "apps.wait_start", "Wait for the instance to start, or open the app's logs if it does not."},
	"this service is part of a compose stack: set read_only in the compose file, or the next deploy drops it":                                                       {"", "compose.edit", "Set read_only on the service in the compose file, then deploy the stack."},
	"it was deleted again while restoring, check the entry and retry":                                                                                               {"", "deleted.retry", "Open Recently deleted, check the entry is still there, then restore it again."},
	"a rehearsal needs Docker Engine 28 or later: this container engine cannot keep the release from reaching the server itself, so none is started":                {"", "docker.upgrade", "Upgrade Docker Engine to 28 or later on this server, then retry."},
	"this container runtime cannot isolate a rehearsal, so none is started":                                                                                         {"", "docker.upgrade", "Run the control plane with Docker Engine 28 or later, then retry."},
	"this control plane cannot pause apps, stop them first":                                                                                                         {"", "apps.stop", "Stop the apps that use the database, then start the restore without the pause option."},
	"deploy budgets are not available":                                                                                                                              {"", "features.enable", "Open Doctor in the dashboard to see what is missing, then retry."},
	"docker pruning cannot be previewed on this control plane":                                                                                                      {"", "features.enable", "Open Doctor in the dashboard to check the Docker connection, then retry."},
	"app metrics are not available on this control plane":                                                                                                           {"", "features.enable", "Open Doctor in the dashboard to see what is missing, then retry."},
	"linked providers are not available on this server":                                                                                                             {"", "features.enable", "Open Doctor in the dashboard to see what is missing, then retry."},
	"This rule was changed since it was loaded. Load it again and retry.":                                                                                           {"", "request.reload", "Load the rule again, make the change, then save."},
	"this key exists as a plain variable and this control plane cannot convert it; run env unset <app> <KEY> first":                                                 {"", "env.unset", "Unset the plain variable, then set it again as a secret."},
	"chart notes are not available on this control plane":                                                                                                           {"", "features.enable", "Open Doctor in the dashboard to see what is missing, then retry."},
	"this app has no port that stays up, so there is nothing to read":                                                                                               {"", "health.add_port", "Set the app's port, deploy it, then retry."},
	"this control plane cannot run deploy checks":                                                                                                                   {"", "features.enable", "Open Doctor in the dashboard to see what is missing, then retry."},
	"this app has no successful deploy of what it runs now":                                                                                                         {"", "deploys.run", "Deploy the app, wait for it to succeed, then retry."},
	"policy exceptions are not available on this control plane":                                                                                                     {"", "features.enable", "Open Doctor in the dashboard to see what is missing, then retry."},
	"statement comparison is not available on this control plane":                                                                                                   {"", "features.enable", "Open Doctor in the dashboard to see what is missing, then retry."},
	"TLS ends at a proxy in front of this server, so a client certificate cannot be checked here; require it on that proxy":                                         {"", "proxy.client_cert", "Require the client certificate on the proxy in front of this server."},
	"this certificate could no longer renew: socket activation turns HTTP-01 off and a client certificate turns TLS-ALPN-01 off; set up DNS-01 or upload one first": {"", "domains.dns01", "Set up DNS-01 or upload a certificate, then retry."},
	"a folder scan is already running":                                                                                                                              {"", "request.wait", "Wait for the running scan to finish, then retry."},
	"folder sizes are not available on this platform":                                                                                                               {"", "disk.check", "Check folder sizes on the server itself."},
	"recovery drills are not available on this control plane":                                                                                                       {"", "features.enable", "Open Doctor in the dashboard to see what is missing, then retry."},
	"file delivery of secrets is not supported by this store":                                                                                                       {"", "features.enable", "Open Doctor in the dashboard to see what is missing, then retry."},
	"this key is not a secret variable of the app, set it as a secret first":                                                                                        {"", "env.set_secret", "Set the key as a secret, then choose file delivery."},
	"the time machine is not available on this server":                                                                                                              {"", "features.enable", "Open Doctor in the dashboard to see what is missing, then retry."},
	"edge settings are not available":                                                                                                                               {"", "features.enable", "Open Doctor in the dashboard to see what is missing, then retry."},
	"autoscaling is not available":                                                                                                                                  {"", "features.enable", "Open Doctor in the dashboard to see what is missing, then retry."},
	"API keys are not available":                                                                                                                                    {"", "features.enable", "Open Doctor in the dashboard to see what is missing, then retry."},
	"parked domain changed, retry":                                                                                                                                  {"", "request.reload", "Load the parked domain again, then retry."},
	"the sign-in gate on this domain already sets that header":                                                                                                      {"", "domains.key_header", "Use another header for the key, or remove it from the sign-in gate."},
	"TLS ends at a proxy in front of this server, so keys cannot be accepted over HTTPS here; check them on that proxy":                                             {"", "proxy.api_keys", "Check the keys on the proxy in front of this server."},
	"this domain already has the most keys allowed; revoke one first":                                                                                               {"", "domains.keys", "List the keys of this domain, revoke one that is not used, then retry."},
	"only a working key that was not rotated yet can be rotated":                                                                                                    {"", "domains.keys", "List the keys of this domain and rotate one that still works, or create a new key."},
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
