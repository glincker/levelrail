package attention

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/apiclient"
)

// KindScheduledTaskFailing is one enabled scheduled task that keeps failing.
const KindScheduledTaskFailing = "scheduled_task_failing"

// KindForcedStop is one app that is killed on its stops because it does not exit when asked.
const KindForcedStop = "forced_stop"

// KindRegistryLoginExpiry is a typed-in registry login that expired or expires soon.
const KindRegistryLoginExpiry = "registry_login_expiry"

// Dashboard paths an item links to.
const (
	linkStatus        = "/status"
	linkBackupTargets = "/settings/backup-targets"
	linkApps          = "/apps/"
	linkNodes         = "/nodes"
	linkDomains       = "/domains"
	linkFirewall      = "/firewall"
	linkApproval      = "/approvals"
	linkCLI           = "/settings/cli-access"
	linkTokens        = "/settings/tokens"
	linkUsers         = "/settings/users"
	linkGitConns      = "/settings/integrations"
	linkUpdates       = "/settings/updates"
	linkDBs           = "/databases/"
	linkSecurity      = "/settings/security"
	linkCenter        = "/security"
	linkAdvisor       = "/resource-advisor"
	linkTeams         = "/settings/teams"
	linkStacks        = "/settings/stacks"
	linkErrors        = "/errors"
	linkPlugins       = "/settings/plugins"
	linkRegistry      = "/settings/registry-credentials"
)

type kindInfo struct {
	title  string
	action string
	link   string
	// linkSubject appends the subject to link.
	linkSubject bool
}

// Kinds the server builds itself that have a title and next step here.
const (
	KindLANAddressMoved = "lan_address_moved"
)

var kindInfos = map[string]kindInfo{
	KindServerLoss:              {"Losing a server would lose data", "Back these up to a target off the server, then run a restore test", "/backups", false},
	KindOfflineDriveStale:       {"The backup drive is out of date", "Plug the drive in and mount it at its folder", "/backups", false},
	KindLANAddressMoved:         {"The home server's address changed", "Open the homelab page, review what broke and apply the fix", "/homelab", false},
	KindDiskUnused:              {"Server %s has unused disk space", "Open the server and grow the disk", linkNodes, false},
	KindRegistryLoginExpiry:     {"Registry login %s expires soon", "Renew the login with a new password or token", linkRegistry, false},
	"disk":                      {"Disk space is low on the data directory", "Free space or grow the disk", linkStatus, false},
	"deploy":                    {"Deploy of %s failed", "Open the app and read the deploy error", linkApps, true},
	"app":                       {"%s is not healthy", "Open the app and check its status and logs", linkApps, true},
	"node":                      {"Node %s is offline", "Check the machine and its agent", linkNodes, false},
	"node_cert":                 {"Agent certificate of %s needs attention", "Re-enroll the node or fix renewal", linkNodes, false},
	"node_agent":                {"Agent on %s is out of date", "Update the agent on that node", linkNodes, false},
	"node_enroll":               {"Node %s joined but never connected", "Check the agent logs and the network path", linkNodes, false},
	"certificate":               {"Certificate for %s needs attention", "Open Domains and check the certificate", linkDomains, false},
	"cert_renewal":              {"Certificate renewal for %s looks stalled", "Open Domains and read the CA error", linkDomains, false},
	"doctor":                    {"Check failed: %s", "Open Status and read the check", linkStatus, false},
	"update":                    {"A new version is available", "Review the release and update", linkUpdates, false},
	KindNodeFailure:             {"Node %s has failed", "Open the node and decide what happens to its apps", linkNodes, false},
	KindNodeHostKey:             {"SSH host key of %s changed", "Verify the new fingerprint on the machine, then accept it", linkNodes, false},
	KindNodeReenroll:            {"Node %s needs to be re-enrolled", "Open the node and use Re-enroll", linkNodes, false},
	KindNodeReboot:              {"Server %s is waiting for a reboot", "Drain the server if it runs apps, then reboot it", linkNodes, false},
	KindNodeOSEOL:               {"Operating system support of server %s needs attention", "Plan an upgrade or move the apps to a supported server", linkNodes, false},
	KindDeviceLogin:             {"CLI login from %s is waiting", "Compare the code and approve or deny it", linkCLI, false},
	KindDeviceLoginResolved:     {"CLI login from %s", "Run the CLI login again if you still need it", linkCLI, false},
	KindApproval:                {"Deploy of %s awaits approval", "Open Approvals and approve or reject it", linkApproval, false},
	KindTokenExpiring:           {"API tokens expire soon", "Rotate: create a replacement token and revoke the old one", linkTokens, false},
	KindTokenExpired:            {"API tokens have expired", "Remove the expired tokens from the token list", linkTokens, false},
	KindTokenExpiredInUse:       {"API tokens expired but were used recently", "Create a replacement token, update its caller and remove the old one", linkTokens, false},
	KindGitConnectionReauth:     {"A git connection needs to be authorized again", "Open the connection and use Re-authorize", linkGitConns, false},
	KindTokenGraceSweepFailing:  {"Rotated API tokens are not being revoked", "Open Status and read the token expiry loop error", linkStatus, false},
	KindGitTokenExpiring:        {"A git access token expires soon", "Rotate the token or paste a new one before it expires", linkGitConns, false},
	KindDataCopy:                {"Data copy into %s needs attention", "Open the database and retry the copy", linkDBs, true},
	KindErrorsAfterDeploy:       {"New errors after the last deploy of %s", "Open Errors, read the cause and roll back or fix it", linkErrors, false},
	KindErrorsSharedCause:       {"Errors of several apps point to %s", "Open Errors and fix the shared cause first", linkErrors, false},
	KindErrorsReturned:          {"Resolved errors of %s are back", "Open Errors and look at what changed", linkErrors, false},
	KindBackupOverdue:           {"Backup of %s is overdue", "Open the database and run a backup", linkDBs, true},
	KindBackupVerifyFailed:      {"Latest backup of %s failed its check", "Run a new backup, then verify it", linkDBs, true},
	KindBackupRetentionRemoved:  {"Retention removed old backups of %s", "Check the retention rule, and pin the backups you want to keep", linkDBs, true},
	KindBackupTargetFailing:     {"Backup target %s is failing", "Open the backup targets, fix the access keys or address and test it", linkBackupTargets, false},
	KindCloudDriveReconnect:     {"Cloud drive %s needs to be reconnected", "Open the backup targets and sign in to the drive again", linkBackupTargets, false},
	KindRestoreDrillFailed:      {"Restore drill of %s failed", "Open the database, read the drill error and run the drill again", linkDBs, true},
	KindInvites:                 {"Invitations are waiting", "Open Users and resend or revoke them", linkUsers, false},
	KindLoginCode:               {"Sign-in code requested from %s", "Show the code only if you asked for it", linkSecurity, false},
	KindLoginApproval:           {"New browser sign-in from %s is waiting", "Approve it only if it is you, otherwise deny it", linkSecurity, false},
	KindLoginAnomaly:            {"Repeated failed sign-ins for %s", "Open the security center and check who is trying", linkCenter, false},
	KindAccountFlagged:          {"Account %s needs a new password", "Change the password, then review sessions", linkCenter, false},
	KindTokenUnused:             {"API token %s is unused and will be disabled", "Use it or revoke it before the grace period ends", linkCenter, false},
	KindDBSecurityUpdates:       {"Databases have security updates available", "Apply the security patches, or open each database's Upgrades tab", linkDBs, false},
	KindDBEOL:                   {"%s runs a release past its end of life", "Plan a major upgrade or restore into a supported version", linkDBs, true},
	KindDBUpgradeFailed:         {"Upgrade of %s did not complete", "Open the database's Upgrades tab and read the reason", linkDBs, true},
	KindDockerGuard:             {"Docker API guard needs a decision", "Review the would-be denials and switch the guard to enforce", linkSecurity, false},
	KindHostPressure:            {"The host is under resource pressure", "Add swap, lower build concurrency or set app memory limits", linkStatus, false},
	KindUpgradeBlocked:          {"The scheduled upgrade to %s did not run", "Open Updates, fix the blocker and re-check or reschedule", linkUpdates, false},
	KindResourceAdvice:          {"Resource advice for %s", "Open the resource advisor and review the suggestion", linkAdvisor, false},
	KindSecretRotationDue:       {"Secret %s is due for rotation", "Open the app environment and rotate it or set a new value", linkApps, false},
	KindEnvChanged:              {"Env changed on %s", "Open the app environment and check the history if this was not expected", linkApps, true},
	KindSecretRotationFail:      {"Rotation of secret %s needs attention", "Open the app environment, read the reason and retry", linkApps, false},
	KindQuotaNearLimit:          {"A resource quota is nearly used up", "Raise the limit or free up resources", linkTeams, false},
	KindMaintenanceLong:         {"%s has been in maintenance for a long time", "End maintenance if the work is done, or let it switch off on its own", linkDomains, false},
	KindGitHostUnreachable:      {"Git host %s is unreachable", "Redeploy a known commit from cache, or wait: queued pushes retry when the host answers", linkApps, false},
	KindNodeCapacity:            {"Node %s is running out of room", "Open the node, review the Capacity card and free space", linkNodes, false},
	KindStackDrift:              {"Stack %s has drifted from its last applied revision", "Open the stack, review the drifted resources and re-apply or update the revision", linkStacks, false},
	KindAdvisoryMatch:           {"%s match a known advisory", "Open the advisories tab, then refresh each app onto a fixed image", linkCenter + "?tab=advisories", false},
	KindFirewallAttackSuggested: {"Blocked traffic is spiking", "Open the firewall and turn on attack mode if this is an attack", linkFirewall, false},
	KindUncleanRestart:          {"Control plane restarted after an unclean stop", "Open Doctor, read the Control plane protection row and the host memory rows", linkStatus, false},
	KindLogBudgetNear:           {"Logs of %s are close to their budget", "Raise the app log budget or reduce what it logs, the oldest lines are trimmed at the limit", linkApps, true},
	KindBaseImageRebuild:        {"Apps need a rebuild on a newer base image", "Open Apps and choose Rebuild all", linkApps, false},
	KindForcedStop:              {"%s is killed when it is stopped", "Open the app services page or run apps stops to see why and fix it", linkApps, true},
	KindScheduledTaskFailing:    {"A scheduled task of %s keeps failing", "Read the last run, fix the cause, then run the task again", linkApps, true},
	KindDBPasswordRotation:      {"The password rotation of %s needs you", "Open the credentials of the database, link the copies or read the reason, then rotate", linkDBs, true},
	KindSQLSchedulePaused:       {"Scheduled SQL on %s paused itself", "Read the reason, check the data, then resume it in the SQL console", linkDBs, true},
	KindDatabaseCollation:       {"Text indexes of %s need a rebuild", "Open the Extensions page of the database and rebuild the indexes, it stays online", linkDBs, true},
	KindSQLScheduleFailing:      {"Scheduled SQL on %s keeps failing", "Run the statement in the SQL console to see the database's message", linkDBs, true},
	KindFixStandingStopped:      {"The automatic fix %s stopped", "Open Status, check the fix, then turn automatic apply on again", linkStatus, false},
	KindGitSourceBroken:         {"Apps cannot read %s", "Open Git integrations and repair the repository or branch", linkGitConns, false},
	KindAppAddressBroken:        {"%s calls an address that does not work", "Open the app environment and fix the address", linkApps, true},
	KindPathRuleRefused:         {"A path rule of %s is not served", "Move both apps into one project, or point the rule at an app of this project", linkDomains, false},
	KindPluginDown:              {"Plugin %s is down", "Open Plugins, read its last output and restart it", linkPlugins, false},
	KindPluginKeyUntrusted:      {"Plugin %s is signed by a key you no longer trust", "Trust the publisher key again, or remove the plugin", linkPlugins + "#plugin-trusted-keys", false},
	KindPluginSourceFailing:     {"Plugin source %s is failing", "Open the marketplace and check the source again", linkPlugins + "#marketplace", false},
	KindPluginUpdates:           {"Plugin updates are available", "Open the marketplace and review each update", linkPlugins + "#marketplace", false},
	KindAccessReviewOverdue:     {"Access review %s is overdue", "Open the compliance tab and finish the review", linkCenter + "?tab=compliance", false},
	KindScheduledDeployMissed:   {"Scheduled deploy of %s did not run", "Open the app's deploys and retry it or schedule it again", linkApps, true},
	KindScheduleFailing:         {"Scheduled work on %s is failing", "Open the app, fix the cause and run it again", linkApps, true},
	KindSleepScheduleFailing:    {"Sleep schedule %s is failing", "Open the schedule, fix the reason and run it again", "/apps", false},
	KindBucketWebhookFailing:    {"Webhook deliveries of bucket %s are failing", "Fix the receiver, then resend the failed deliveries of the webhook", "/storage", false},
	KindBucketExpiryFailing:     {"Expiry rules of bucket %s are failing", "Open the bucket's expiry rules, fix the cause and check them with a dry run", "/storage", false},
	KindPipelineSyncFailing:     {"Pipeline file sync of %s is failing", "Fix the pipeline file or the repository access, then sync again", linkApps, true},
	KindDDNSFailing:             {"Dynamic DNS updates are failing", "Check the DNS provider credentials and the last error", "/settings/platform/ingress#dynamic-dns", false},
	KindAutoPromoteFailed:       {"Auto promote of %s failed", "Open the app, read the reason and promote again", linkApps, true},
	KindRestoreFailed:           {"Restore of %s failed", "Open the history, read the error and restore again", linkStatus, false},
	KindMoveFailed:              {"Move of %s failed", "Check where it runs and move it again", linkApps, true},
	KindSmokeFailed:             {"Smoke checks of %s failed", "Read the failed check, fix it and deploy again", linkApps, true},
	KindAutoRollback:            {"%s was rolled back automatically", "Open the failed deploy, fix the cause and ship again", linkApps, true},
	KindStackApplyFailed:        {"Stack %s failed to apply", "Open the revision, read the reason, then apply a fix or roll back", linkStacks, false},
	KindExternalAppDown:         {"External app %s is not running", "Open the app to see its containers and logs", "/external-apps/", true},
	KindDeviceConfig:            {"Configuration of %s needs a look", "Open the homelab page and review the device", "/homelab", false},
	KindProviderOutage:          {"%s reports a problem", "Check the provider status page before debugging your own app", linkApps, false},
	KindLogPatternNew:           {"%s logs a new error", "Open the logs error tab and check what the deploy changed", linkApps, true},
	KindThreat:                  {"%s looks hijacked", "Open the server and stop or cut off the container", linkNodes, false},
	KindNodeTransfer:            {"Server %s may exceed its transfer allowance", "Open the server and check the transfer card", linkNodes, false},
	KindProxmoxBackup:           {"Proxmox backup of %s needs a look", "Open the homelab page and run the backup again", "/homelab", false},
	KindNASProblem:              {"%s reports a problem", "Open the homelab page and check the storage server", "/homelab", false},
	KindBMCFault:                {"Hardware of %s reports a fault", "Open the server and check the management controller sensors", linkNodes, false},
	KindHostIO:                  {"Disk or network of %s is struggling", "Open the server and check the disk and network card", linkNodes, false},
	KindPatchBatch:              {"Update of server %s did not finish", "Open Servers and update the remaining servers", linkNodes, false},
	KindDockerDown:              {"Docker is not reachable", "Start Docker on this server, then check Control plane health", "/settings/control-plane-health", false},
	KindSelfUpgradeFailed:       {"The upgrade to %s did not complete", "Open Updates, read the reason, then retry or acknowledge it", linkUpdates, false},
	KindNodeDrainStopped:        {"Drain of %s stopped", "Fix the cause and drain again, or uncordon the server", linkNodes, false},
	KindDatabaseCopyBroken:      {"Read copy of %s is not healthy", "Remove the copy and add it again", linkDBs, true},
	KindNodeBaselineDrift:       {"Server %s changed since its baseline", "Review the changes, then accept them as the new baseline", linkNodes, false},
	KindWebhookSilent:           {"The git webhook of %s has never delivered", "Add the webhook on the git provider with these values, or register it again", linkApps, true},
	KindLBBackendDown:           {"A backend of %s is down", "Open the load balancer, read the failing backend and fix or drain it", linkApps, true},
	KindRedisMemory:             {"%s is close to its memory limit", "Raise maxmemory, pick an eviction policy or remove keys", linkDBs, true},
	KindBackupPaused:            {"Backups of %s are paused", "Resume the backup schedule", linkStatus, false},
	KindMonitorPaused:           {"Monitor %s is paused", "Resume the monitor or delete it", linkStatus, false},
	KindMonitorBlocked:          {"Monitor %s resolves only to private addresses", "Allow private networks on the control plane, or monitor a public name", linkStatus, false},
	KindTaskDisabled:            {"A scheduled task of %s is turned off", "Open the task and enable it, or delete it", linkApps, true},
	KindReclaimLimitOOM:         {"%s was OOM killed since its limit was lowered", "Open Servers and revert it on the Reclaimable memory card", linkNodes, false},
	KindSandboxExpiring:         {"Sandbox %s expires soon", "Open Sandboxes and extend it", "/sandboxes", false},
	KindWebhookInboxExpiring:    {"Webhooks waiting for %s are about to be dropped", "Open the webhook inbox and replay them", linkApps, true},
	KindDBParamsStaged:          {"Parameter changes of %s were never applied", "Open the parameters card, then apply or discard them", linkDBs, true},
}

// newItem builds an item with its stable id, one-line title, next action and
// dashboard link filled in from its kind.
func newItem(severity, kind, subject, detail string) Item {
	it := Item{Severity: severity, Kind: kind, Subject: subject, Detail: detail, ID: kind + ":" + subject}
	decorate(&it)
	return it
}

// ForTeamInvites points an invitations row that holds only team invites at Teams.
func ForTeamInvites(it Item) Item {
	it.Link, it.Action = linkTeams, "Open Teams and resend or revoke them"
	return it
}

// NewItem is newItem for callers outside this package, such as the server's
// attention feed.
func NewItem(severity, kind, subject, detail string) Item {
	return newItem(severity, kind, subject, detail)
}

func decorate(it *Item) {
	if it.Class == "" {
		it.Class = ClassOf(it.Kind, it.Subject)
	}
	info, ok := kindInfos[it.Kind]
	if !ok {
		return
	}
	if it.Title == "" {
		it.Title = info.title
		if strings.Contains(info.title, "%s") {
			it.Title = fmt.Sprintf(info.title, it.Subject)
		}
	}
	if it.Action == "" {
		it.Action = info.action
	}
	if it.Link == "" {
		it.Link = info.link
		if info.linkSubject {
			it.Link += it.Subject
		}
	}
}

func fromFeed(f apiclient.AttentionFeedItem) Item {
	it := Item{
		Severity: f.Severity, Kind: f.Kind, Subject: f.Subject, Detail: f.Detail,
		ID: f.ID, Title: f.Title, Action: f.Action, Link: f.Link, Params: f.Params, Class: f.Class,
	}
	decorate(&it)
	return it
}

func codeParams(code string) map[string]string {
	if code == "" {
		return nil
	}
	return map[string]string{"code": code}
}

// ShellArg quotes s for a POSIX shell when it needs it.
func ShellArg(s string) string {
	plain := s != "" && !strings.HasPrefix(s, "~") && strings.IndexFunc(s, func(r rune) bool {
		return r > unicode.MaxASCII || (!unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_./:@~", r))
	}) < 0
	if plain {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ClientCommand is set by importers from the brand, which this package must not import (fan-in).
var ClientCommand = "cli"

// NoCommandReason is why a kind carries no command, "" when it has one.
func NoCommandReason(kind string) string {
	switch kind {
	case KindDeviceLogin:
		return "a CLI login is approved only by a person signed in to the dashboard"
	case KindTokenGraceSweepFailing:
		return "the expiry loop error is only on the dashboard Status page"
	case KindGitHostUnreachable:
		return "nothing to run, queued pushes retry when the host answers"
	case KindNodeBaselineDrift:
		return "baseline changes are reviewed and accepted on the server page"
	}
	return ""
}

// Feed kinds the server names itself and this package has no constant for.
const (
	kindCertRevoked       = "certificate_revoked"
	kindCertOCSP          = "certificate_ocsp"
	kindBackupUnprotected = "backup_unprotected"
	kindRestoreUnproven   = "backup_restore_unproven"
	kindRehearsal         = "backup_recovery_rehearsal"
	kindOrphanedData      = "orphaned_data"
	kindRestoreNeeds      = "restore_needs_attention"
	kindAnnouncement      = "announcement"
	kindAnnouncementOptIn = "announcements_optin"
	kindPipelineFailed    = "pipeline_failed"
	kindPublishLock       = "publish_lock_waiting"
)

var untitledKinds = []string{
	kindCertRevoked, kindCertOCSP, kindBackupUnprotected, kindRestoreUnproven, kindOrphanedData, kindRestoreNeeds,
	kindRehearsal, KindLanguageEOL, KindImageGone, KindUnsavedAppData, KindMailStuck, KindMailRecordWrong, KindMailQueueUnread,
	KindMailCertFailed, KindMailCertEnding, KindMailCertUntrusted,
	kindAnnouncement, kindAnnouncementOptIn, KindDeployInterrupted, KindDeployRefused, KindBuildQueuePaused, KindFunctionQueue,
	kindPipelineFailed, kindPublishLock, KindLogDrainMissed,
}

// Kinds lists every kind an item can have.
func Kinds() []string {
	out := slices.Clone(untitledKinds)
	for k := range kindInfos {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// FillCommands sets the CLI next step on items that have none, such as server built ones.
func FillCommands(items []Item) {
	for i := range items {
		if items[i].Command == "" {
			items[i].Command = commandFor(items[i])
		}
	}
}

// commandFor returns the CLI next step for an item, or "" when there is none.
func commandFor(it Item) string {
	// A control character could disguise what a pasted command does, a leading dash would read as a flag.
	unsafeArg := false
	arg := func(v string) string {
		if v == "" || strings.HasPrefix(v, "-") || strings.IndexFunc(v, unicode.IsControl) >= 0 {
			unsafeArg = true
		}
		return ShellArg(v)
	}
	// with appends the argument, so a command never prints without the one it needs.
	with := func(words string, values ...string) string {
		for _, v := range values {
			words += " " + arg(v)
		}
		return words
	}
	var args string
	switch it.Kind {
	case KindSleepScheduleFailing:
		args = with("attention fix", it.ID)
	case KindBucketWebhookFailing:
		args = "storage buckets list"
		if it.Params["bucket_id"] != "" && it.Params["webhook_id"] != "" {
			args = with("attention fix", it.ID)
		}
	case KindBucketExpiryFailing:
		args = "storage buckets list"
		if it.Params["bucket_id"] != "" {
			args = with("storage buckets lifecycle get", it.Params["bucket_id"])
		}
	case KindPipelineSyncFailing:
		args = with("pipelines sync", it.Subject)
	case KindDDNSFailing:
		args = "settings ddns status"
	case KindAutoPromoteFailed:
		args = with("apps auto-promote", it.Subject)
	case "deploy", "doctor", "disk", KindBackupOverdue, KindRestoreDrillFailed, KindScheduledTaskFailing,
		"node_cert", "node_agent", KindBaseImageRebuild, KindDBSecurityUpdates,
		KindBuildQueuePaused, KindPluginDown, KindStatusWebhookPaused, KindNotificationChannelFailing, KindExternalAppDown:
		args = with("attention fix", it.ID)
	case KindMaintenanceLong:
		// A domain no app owns has no maintenance switch in the CLI.
		if it.Params["app"] != "" {
			args = with("attention fix", it.ID)
		}
	case KindWebhookSilent:
		args = with("apps git-source webhook", it.Subject)
	case KindLBBackendDown:
		args = with("lb status", it.Subject)
	case KindBackupTargetFailing:
		args = with("backup-targets test", it.Subject)
	case KindRedisMemory:
		args = with("databases redis-usage", it.Subject)
	case KindReclaimLimitOOM:
		args = with("apps reclaim-limit revert", it.Subject)
	case KindSandboxExpiring:
		args = with("sandboxes get", it.Subject)
		if s := it.Params["extend_seconds"]; s != "" {
			args = with("sandboxes extend", it.Subject) + with(" --ttl", s)
		}
	case KindWebhookInboxExpiring:
		args = with("apps inbox list", it.Subject)
	case KindDBParamsStaged:
		args = with("databases params show", it.Subject)
	case "app":
		args = with("apps diagnose", it.Subject)
	case KindErrorsAfterDeploy:
		args = with("attention fix", it.ID)
	case KindErrorsSharedCause, KindErrorsReturned:
		args = "errors causes"
	case KindLanguageEOL:
		args = "apps runtimes"
	case KindUnsavedAppData:
		args = with("apps unsaved", it.Subject)
	case KindMailStuck, KindMailRecordWrong, KindMailQueueUnread:
		args = "mail delivery"
	case KindMailCertFailed, KindMailCertEnding, KindMailCertUntrusted:
		args = "mail cert status"
	case KindForcedStop:
		args = with("apps stops", it.Subject)
	case "node", "node_enroll", KindNodeFailure, KindNodeHostKey, KindNodeReenroll, KindNodeOSEOL, KindNodeReboot:
		args = with("nodes get", it.Subject)
	case KindNodeCapacity:
		// "nodes get" has no record to show for the control plane server; capacity takes its id.
		id := it.Params["node_id"]
		if id == "" {
			id = it.Subject
		}
		args = with("nodes capacity", id)
	case "certificate", "cert_renewal", kindCertRevoked, kindCertOCSP:
		args = with("domains diagnose", it.Subject)
	case KindOfflineDriveStale:
		args = "backups drive remote status"
	case KindLANAddressMoved:
		args = "network-devices lan-address"
	case KindBackupPaused, KindMonitorPaused, KindTaskDisabled:
		args = with("attention fix", it.ID)
	case KindMonitorBlocked:
		args = with("monitors results", cmp.Or(it.Params["monitor_id"], it.Subject))
	case KindDataCopy:
		args = with("databases get", it.Subject)
	case KindBackupVerifyFailed:
		args = with("backups list", it.Subject)
	case KindImageGone:
		args = "images upstream"
	case KindBackupRetentionRemoved:
		args = with("backups list", it.Subject)
		if volume := it.Params["volume"]; volume != "" {
			args = with("app-volume-backups list", it.Params["app"], volume)
		}
	case KindCloudDriveReconnect:
		args = "backup-targets list"
	case KindDBEOL, KindDBUpgradeFailed:
		args = with("databases upgrades", it.Subject)
	case kindPipelineFailed:
		args = "pipelines runs --all"
	case kindPublishLock:
		args = with("apps lock", it.Subject) + " --status"
	case KindApproval:
		args = with("deploy-approvals list --service", it.Subject)
	case KindLoginApproval, KindLoginCode:
		args = "auth sign-in-requests list"
	case KindDeviceLoginResolved:
		args = "auth login --device"
	case KindTokenExpiring, KindTokenExpired, KindTokenExpiredInUse, KindTokenUnused:
		args = "tokens list"
	case KindGitConnectionReauth, KindGitTokenExpiring:
		args = "git-providers"
	case "update":
		args = "upgrade --check"
	case KindNodeDrainStopped:
		args = with("nodes drains", it.Subject)
	case KindDatabaseCopyBroken:
		args = with("databases copies list", it.Subject)
	case KindDockerDown:
		args = "doctor"
	case KindSelfUpgradeFailed:
		if it.Params["attempt"] != "" {
			args = with("upgrade retry", it.Params["attempt"])
		} else {
			args = "upgrade --history"
		}
	case KindUpgradeBlocked:
		args = "upgrade schedule show"
	case KindRegistryLoginExpiry:
		args = "registry-credentials list"
	case KindInvites:
		args = "invites list"
		if it.Link == linkTeams {
			args = "teams list"
		}
	case KindLoginAnomaly:
		args = "audit-log --failed"
	case KindAccountFlagged:
		args = "security sessions list"
	case KindDockerGuard:
		args = "docker-guard status"
	case KindHostPressure:
		args = "status"
		if it.Params["no_swap"] == "true" {
			args = with("attention fix", it.ID)
		}
	case KindRestoreFailed:
		switch it.Params["operation"] {
		case "volume_restore":
			args = with("app-volume-backups restores", it.Subject, it.Params["volume"])
		case "volume_clone":
			args = with("app-volume-backups clone-restores", it.Subject, it.Params["volume"])
		case "clone":
			args = with("databases get", it.Subject)
		case "compose_db_restore":
			args = with("apps get", it.Subject)
		default:
			args = with("backups restores", it.Subject)
		}
	case KindMoveFailed:
		if it.Params["operation"] == "database_move" {
			args = with("databases get", it.Subject)
		} else {
			args = with("apps moves list", it.Subject)
		}
	case KindLogDrainMissed:
		args = with("attention fix", it.ID)
	case KindUncleanRestart:
		args = "doctor"
	case KindResourceAdvice:
		args = "advisor findings"
	case KindSecretRotationDue, KindSecretRotationFail:
		args = with("apps secrets rotation list", it.Params["app"])
	case KindEnvChanged:
		args = with("apps env history", it.Subject)
	case KindQuotaNearLimit:
		args = with("quota show", it.Params["scope"], it.Params["scope_id"])
	case KindStackDrift:
		args = with("stack drift", it.Subject)
	case KindAdvisoryMatch:
		args = "security advisories match"
	case KindFirewallAttackSuggested:
		args = "firewall ingress status"
	case KindLogBudgetNear:
		args = with("attention fix", it.ID)
	case KindDBPasswordRotation:
		args = with("databases rotate-password --dry-run", it.Subject)
	case KindDatabaseCollation:
		args = with("databases collation fix", it.Subject)
	case KindSQLSchedulePaused, KindSQLScheduleFailing:
		// A change with an unknown result is read first, never resumed from here.
		if it.Kind == KindSQLSchedulePaused && it.Params["schedule_id"] != "" && it.Params["reason"] != "unsure" {
			args = with("attention fix", it.ID)
		} else {
			args = with("databases sql-schedules runs", it.Subject, strings.TrimPrefix(it.ID, it.Kind+":"))
		}
	case KindGitSourceBroken:
		args = "apps git-source health"
	case KindAppAddressBroken:
		args = with("apps addresses", it.Subject)
	case KindWebhookRejected:
		args = with("apps git-source rotate-secret", it.Subject)
	case KindBranchDeleted:
		args = with("apps git-source get", it.Subject)
	// The server names these two kinds. A pending plan is read before anything runs.
	case "stack_sync_failed":
		args = with("stack sync refresh", it.Subject)
	case "stack_sync_pending":
		args = with("stack sync status", it.Subject)
	case "log_drain_failing":
		args = with("apps log-drain get", it.Subject)
	case KindPathRuleRefused:
		args = with("domains forwarders show", it.Params["app"], it.Subject)
	case KindFixStandingStopped:
		args = "fixes auto"
	case KindPluginKeyUntrusted:
		args = "plugins trust list"
	case KindPluginSourceFailing:
		args = "plugins marketplace refresh"
	case KindPluginUpdates:
		args = "plugins marketplace search"
	case KindAccessReviewOverdue:
		args = "compliance access-review list"
	case KindDiskUnused:
		args = with("nodes disk-grow", it.Subject)
	case KindScheduledDeployMissed, KindAutoRollback, KindScheduleFailing:
		args = with("apps deploys list", it.Subject)
	case KindSmokeFailed:
		args = with("apps smoke result", it.Subject)
	case KindStackApplyFailed:
		args = with("stack history", it.Subject)
	case KindDeviceConfig:
		args = "device-configs list"
	case KindProviderOutage:
		args = "system provider-status"
	case KindLogPatternNew:
		args = with("logs patterns", it.Subject)
	case KindThreat:
		args = "nodes resource-usage"
	case KindNodeTransfer:
		args = "nodes resource-usage"
	case KindProxmoxBackup:
		args = "system proxmox"
	case KindNASProblem:
		args = "system " + it.Params["source"]
	case KindBMCFault:
		args = with("nodes bmc", it.Subject)
	case KindHostIO:
		args = "nodes resource-usage"
	case KindPatchBatch:
		args = "nodes patch-batch status"
	case KindDeployInterrupted, KindDeployRefused:
		args = with("apps deploys list", it.Subject)
	case KindFunctionQueue:
		args = with("functions queue status", it.Subject)
	case kindBackupUnprotected:
		args = "backups coverage --unprotected"
	case kindRestoreUnproven, KindServerLoss:
		args = "backups coverage"
	case kindRehearsal:
		args = "control-plane gameday --last"
	case kindOrphanedData:
		args = "volumes-orphaned"
	case kindRestoreNeeds:
		// Undo leaves different things behind per app, the timeline names them.
		if app := it.Params["app"]; app != "" {
			args = with("apps timeline", app)
		} else {
			args = with("apps projects restore-schedule get", it.Params["project"])
		}
	case kindAnnouncement:
		args = "announcements ls"
	case kindAnnouncementOptIn:
		args = "settings runtime get updates.announcements"
	}
	if args == "" || unsafeArg {
		return ""
	}
	return ClientCommand + " " + args
}

// deviceLoginResolvedItems lists recent expired and denied CLI logins as
// informational items, skipping anything dismissed.
func deviceLoginResolvedItems(resolved []apiclient.DeviceActivity, now time.Time) []Item {
	var items []Item
	for _, d := range resolved {
		if d.Dismissed || (d.State != apiclient.DeviceLoginExpired && d.State != apiclient.DeviceLoginDenied) {
			continue
		}
		name := d.ClientName
		if name == "" {
			name = "an unnamed client"
		}
		detail := "a CLI login from " + name
		if d.RequesterIP != "" {
			detail += " (" + d.RequesterIP + ")"
		}
		if d.State == apiclient.DeviceLoginExpired {
			detail += " expired before it was approved"
		} else {
			detail += " was denied"
		}
		detail += ", " + ago(now.Sub(d.ExpiresAt)) + " ago. Run " + ClientCommand + " auth login --device again if you still need it"
		it := newItem(Info, KindDeviceLoginResolved, name, detail)
		it.ID = KindDeviceLoginResolved + ":" + d.ID + ":" + d.State
		it.Params = map[string]string{"state": d.State, "audit_path": d.AuditPath}
		items = append(items, it)
	}
	return items
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "under a minute"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	}
	return fmt.Sprintf("%d h", int(d.Hours()))
}
