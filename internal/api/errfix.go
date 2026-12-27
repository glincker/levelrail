package api

// errorGuide is the fix id and one line next step a typed error carries.
// An empty code keeps the status-derived code so existing clients still branch on it.
type errorGuide struct {
	code, fixID, next string
}

func (g errorGuide) fix() *errorFix { return &errorFix{ID: g.fixID, Label: g.next} }

// messageGuides types the most hit plain messages in one place instead of at each call site.
var messageGuides = map[string]errorGuide{
	"app not found":                            {errCodeAppNotFound, "apps.list", "List your apps to find the exact name, then retry."},
	"database not found":                       {errCodeDatabaseNotFound, "databases.list", "List your databases to find the exact name, then retry."},
	"node not found":                           {errCodeNodeNotFound, "nodes.list", "List the nodes to find the exact id or name, then retry."},
	"an app with this name already exists":     {errCodeAppNameTaken, "apps.rename", "Choose another app name, or open the existing app instead."},
	"a database with this name already exists": {errCodeDatabaseNameTaken, "databases.rename", "Choose another database name, or open the existing one instead."},
	"a deploy for this app is already running": {errCodeDeployInProgress, "deploys.wait", "Wait for the running deploy to finish or cancel it, then deploy again."},
	"secrets are not configured on this control plane (no master key set)":                   {errCodeMasterKeyMissing, "settings.master_key", "Set the control plane master key, restart it, then retry."},
	"no git source connected for this app":                                                   {errCodeGitSourceMissing, "apps.connect_git", "Connect a git source to the app, then retry."},
	"registry credential not found":                                                          {errCodeRegistryCredGone, "registries.list", "List registry credentials and use one of the names shown."},
	"backup not found":                                                                       {errCodeBackupNotFound, "backups.list", "List the backups and pick an id that is still listed."},
	"port must be between 1 and 65535":                                                       {errCodePortInvalid, "ports.fix", "Use a port number from 1 to 65535."},
	"bucket quota exceeded":                                                                  {"", "quota.raise", "Delete objects or raise the bucket quota, then upload again."},
	"telemetry is not configured on this control plane":                                      {errCodeTelemetryNotConfig, "settings.telemetry", "Turn telemetry storage on in the control plane settings, then retry."},
	"request body too large":                                                                 {"", "request.shrink", "Send a smaller body, or split the upload into several requests."},
	"too many failed attempts, try again later":                                              {"", "request.wait", "Wait a few minutes before trying again."},
	"too many attempts, try again later":                                                     {"", "request.wait", "Wait a few minutes before trying again."},
	"project not found":                                                                      {"", "projects.list", "Open Projects and pick one that is still listed, then retry."},
	"environment not found":                                                                  {"", "environments.list", "List the project environments and pick one that still exists."},
	"backup target not found":                                                                {"", "backups.targets", "List the backup targets, or add one, then pick it again."},
	"deploy attempt not found":                                                               {"", "deploys.list", "List the deploys for this app and pick one that is still there."},
	"restores are not configured on this control plane (no master key set)":                  {"", "settings.master_key", "Set the control plane master key, restart it, then retry."},
	"git sources are not configured on this control plane (no master key set)":               {"", "settings.master_key", "Set the control plane master key, restart it, then retry."},
	"backups are not configured on this control plane (no master key set)":                   {"", "settings.master_key", "Set the control plane master key, restart it, then retry."},
	"email settings are not configured on this control plane (no master key set)":            {"", "settings.master_key", "Set the control plane master key, restart it, then retry."},
	"the github app connection requires a master key to be configured on this control plane": {"", "settings.master_key", "Set the control plane master key, restart it, then retry."},
	"invalid request body":                                                                   {"", "request.body", "Send a JSON body that matches the request shape in the API reference."},
	"invalid JSON body":                                                                      {"", "request.body", "Send a JSON body that matches the request shape in the API reference."},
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
