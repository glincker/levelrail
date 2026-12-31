// Package attention builds the list of things an operator should look at
// right now, shared by the CLI and the MCP server.
package attention

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Severity levels, critical first. Info is for resolved items that need no
// action, such as a login that expired.
const (
	Critical = "critical"
	Warning  = "warning"
	Info     = "info"
)

// Disk thresholds mirror web/src/lib/diskPressure.ts.
const (
	diskWarnFreePercent     = 10.0
	diskCriticalFreePercent = 5.0
)

// Item is one thing that needs an operator's attention.
type Item struct {
	Severity string `json:"severity"`
	Kind     string `json:"kind"`
	Subject  string `json:"subject"`
	Detail   string `json:"detail"`
	// Fixable is set on deploy and app items whose diagnosis carries a
	// one-click fix.
	Fixable bool `json:"fixable,omitempty"`
	// NoBulk marks an item "attention fix --all" has nothing to run for.
	NoBulk bool `json:"-"`
	// Command is a runnable CLI next step, empty when only the dashboard can act.
	Command string `json:"command,omitempty"`
	// ID is stable across polls for the same condition. Title is one plain
	// line, Action the next step, Link a dashboard path to do it in.
	ID     string            `json:"id"`
	Title  string            `json:"title"`
	Action string            `json:"action"`
	Link   string            `json:"link"`
	Params map[string]string `json:"params,omitempty"`
	// Class is ClassIncident or ClassRecommendation.
	Class string `json:"class"`
	// Tier is one of the Tier constants and Group the root cause key; both
	// come from Assess.
	Tier  string `json:"tier,omitempty"`
	Group string `json:"group,omitempty"`
	// coveredBy is the ID of the item that reports this same failure.
	coveredBy string
}

// Input is everything Build reads; any field may be zero when its
// endpoint was unavailable.
type Input struct {
	Apps    []apiclient.AppStatusEntry
	Nodes   []apiclient.NodeResource
	Certs   []apiclient.CertificateResource
	Doctor  apiclient.SystemDoctorResource
	Failed  []apiclient.FailedDeployResource
	Status  apiclient.SystemStatusResource
	Updates apiclient.UpdatesResource
	// Devices are CLI logins waiting for approval, Approvals are pending
	// deploy approvals. Now defaults to time.Now when zero.
	Devices   []apiclient.DevicePendingLogin
	Approvals []apiclient.DeployApprovalResource
	// Resolved are recent expired or denied CLI logins the caller has not
	// dismissed. Feed holds the server-built items for tokens, data copies,
	// backups and invitations, already limited to what the caller may see.
	Resolved []apiclient.DeviceActivity
	Feed     []apiclient.AttentionFeedItem
	Now      time.Time
}

// Item kinds that block on a person, ranked ahead of other items of the
// same severity.
const (
	KindNodeReenroll            = "node_reenroll"
	KindNodeFailure             = "node_failure"
	KindNodeHostKey             = "node_host_key"
	KindDeviceLogin             = "device_login"
	KindDeviceLoginResolved     = "device_login_resolved"
	KindApproval                = "approval"
	KindTokenExpiring           = "token_expiring"       //nolint:gosec // item kind name, not a credential
	KindTokenExpired            = "token_expired"        //nolint:gosec // item kind name, not a credential
	KindTokenExpiredInUse       = "token_expired_in_use" //nolint:gosec // item kind name, not a credential
	KindGitConnectionReauth     = "git_connection_reauth"
	KindTokenGraceSweepFailing  = "token_grace_sweep_failing" //nolint:gosec // item kind name, not a credential
	KindGitTokenExpiring        = "git_token_expiring"        //nolint:gosec // item kind name, not a credential
	KindDataCopy                = "data_copy"
	KindBackupOverdue           = "backup_overdue"
	KindRestoreDrillFailed      = "restore_drill_failed"
	KindBackupVerifyFailed      = "backup_verify_failed"
	KindInvites                 = "invites"
	KindLoginCode               = "login_code"
	KindLoginApproval           = "login_approval"
	KindLoginAnomaly            = "login_anomaly"
	KindAccountFlagged          = "account_flagged"
	KindTokenUnused             = "token_unused" //nolint:gosec // item kind name, not a credential
	KindDBSecurityUpdates       = "db_security_updates"
	KindDBEOL                   = "db_eol"
	KindDBUpgradeFailed         = "db_upgrade_failed"
	KindDockerGuard             = "docker_guard"
	KindHostPressure            = "host_pressure"
	KindUpgradeBlocked          = "upgrade_blocked"
	KindResourceAdvice          = "resource_advice"
	KindSecretRotationDue       = "secret_rotation_due"
	KindSecretRotationFail      = "secret_rotation_failed"
	KindQuotaNearLimit          = "quota_near_limit"
	KindAccessReviewOverdue     = "access_review_overdue"
	KindMaintenanceLong         = "maintenance_long"
	KindGitHostUnreachable      = "git_host_unreachable"
	KindFirewallAttackSuggested = "firewall_attack_suggested"
	KindNodeCapacity            = "node_capacity"
	KindStackDrift              = "stack_drift"
	KindUncleanRestart          = "unclean_restart"
	KindAdvisoryMatch           = "advisory_match"
	KindDeployInterrupted       = "deploy_interrupted"
	KindDeployRefused           = "deploy_refused"
	KindBuildQueuePaused        = "build_queue_paused"
	KindFunctionQueue           = "function_queue"
	KindEnvChanged              = "env_changed"
	KindLogBudgetNear           = "log_budget_near"
	KindLogDrainMissed          = "log_drain_missed"
	KindBaseImageRebuild        = "base_image_rebuild"
	KindFixStandingStopped      = "fix_standing_stopped"
	KindGitSourceBroken         = "git_source_broken"
	KindAppAddressBroken        = "app_address_broken"
	KindPathRuleRefused         = "path_rule_refused"
)

func deviceLoginItems(devices []apiclient.DevicePendingLogin, now time.Time) []Item {
	items := make([]Item, 0, len(devices))
	for _, d := range devices {
		if !d.ExpiresAt.IsZero() && !d.ExpiresAt.After(now) {
			continue
		}
		subject := d.ClientName
		if subject == "" {
			subject = "unnamed client"
		}
		detail := "a CLI login is waiting for approval"
		if d.RequesterIP != "" {
			detail += " from " + d.RequesterIP
		}
		if !d.ExpiresAt.IsZero() {
			detail += fmt.Sprintf(", expires in %d min", int(d.ExpiresAt.Sub(now).Minutes())+1)
		}
		detail += ". A signed-in operator must approve it in the dashboard under Settings > CLI access"
		it := newItem(Warning, KindDeviceLogin, subject, detail)
		it.ID += ":" + strconv.FormatInt(d.CreatedAt.Unix(), 10)
		items = append(items, it)
	}
	return items
}

// approvalDeleteApp is the wire action of a parked app delete.
const approvalDeleteApp = "delete_app"

func approvalItems(approvals []apiclient.DeployApprovalResource) []Item {
	items := make([]Item, 0, len(approvals))
	for _, a := range approvals {
		by := a.RequestedByName
		if by == "" {
			by = a.RequestedBy
		}
		if a.Action == approvalDeleteApp {
			it := newItem(Warning, KindApproval, a.ServiceName, "deletion requested by "+by+" awaits approval")
			it.Title = "Deletion of " + a.ServiceName + " awaits approval"
			items = append(items, it)
			continue
		}
		items = append(items, newItem(Warning, KindApproval, a.ServiceName, a.Action+" of "+a.Image+" requested by "+by+" awaits approval"))
	}
	return items
}

// severityRank orders critical, then warning, then info.
func severityRank(s string) int {
	switch s {
	case Critical:
		return 0
	case Info:
		return 2
	}
	return 1
}

// acmeReason appends the CA's failure reason to a certificate detail.
func acmeReason(c apiclient.CertificateResource) string {
	if c.ACMEFailure == nil || c.ACMEFailure.Reason == "" {
		return ""
	}
	return ". Last CA error: " + c.ACMEFailure.Reason
}

// kindRank sorts items that wait on a person ahead of the rest.
func kindRank(kind string) int {
	if kind == KindDeviceLogin || kind == KindApproval {
		return 0
	}
	return 1
}

func diskItem(s apiclient.SystemStatusResource) (Item, bool) {
	if s.DataDirTotalBytes <= 0 {
		return Item{}, false
	}
	pct := float64(s.DataDirFreeBytes) / float64(s.DataDirTotalBytes) * 100
	detail := fmt.Sprintf("%.1f%% free (%d of %d bytes)", pct, s.DataDirFreeBytes, s.DataDirTotalBytes)
	switch {
	case pct < diskCriticalFreePercent:
		return newItem(Critical, "disk", "data dir", detail), true
	case pct < diskWarnFreePercent:
		return newItem(Warning, "disk", "data dir", detail), true
	}
	return Item{}, false
}

// nodeAgentItems flags a node's agent certificate (ADR 021) and an agent
// older than the control plane's minimum version.
func nodeAgentItems(n apiclient.NodeResource, now time.Time) []Item {
	var items []Item
	if k := n.SSHHostKey; k != nil && k.Mismatch {
		items = append(items, nodeHostKeyItem(n, k))
	}
	reenroll := n.Cert != nil && n.Cert.KeyOrigin == keyOriginReenroll
	if reenroll {
		items = append(items, nodeReenrollItem(n, now))
	}
	if c := n.Cert; c != nil && (!reenroll || c.State == "revoked") {
		expires := ""
		if c.NotAfter != nil {
			expires = c.NotAfter.Format("2006-01-02")
		}
		switch c.State {
		case "expired":
			items = append(items, newItem(Critical, "node_cert", n.Name, "agent certificate expired "+expires+": re-enroll the node"))
		case "critical":
			items = append(items, newItem(Critical, "node_cert", n.Name, "agent certificate expires "+expires+", renewal is failing"+renewalDetail(c.Renewal)))
		case "expiring":
			items = append(items, newItem(Warning, "node_cert", n.Name, "agent certificate expires "+expires+", renewal is failing"+renewalDetail(c.Renewal)))
		case "revoked":
			items = append(items, newItem(Warning, "node_cert", n.Name, "agent certificate revoked: re-enroll or delete the node"))
		}
	}
	if a := n.Agent; a != nil && a.Outdated {
		v := a.Version
		if v == "" {
			v = "unknown version"
		}
		items = append(items, newItem(Warning, "node_agent", n.Name, "agent "+v+" is older than the minimum "+a.MinVersion))
	}
	return items
}

// appItem names the cause and fix when the server sends them.
func appItem(a apiclient.AppStatusEntry) Item {
	it := newItem(Critical, "app", a.Name, a.Status.Label)
	if a.Status.Cause == "" {
		return it
	}
	it.Title = a.Name + ": " + a.Status.Cause
	if msg := SafeErrorText(a.Status.Message); msg != "" {
		it.Detail = msg
	}
	if a.Status.Fix != "" {
		it.Action = a.Status.Fix
	}
	if a.Status.FixTarget != "" {
		it.Link += "/" + a.Status.FixTarget
	}
	return it
}

// localNodeSubject is the node_capacity subject of the control plane server.
const localNodeSubject = "local"

// sameDeployFailure reports whether the app's failing condition came from its failed deploy.
func sameDeployFailure(a apiclient.AppStatusEntry, f apiclient.FailedDeployResource) bool {
	if a.Name != f.ServiceName {
		return false
	}
	if a.Status.Reason != "" && a.Status.Reason == f.Reason {
		return true
	}
	return a.Status.Message != "" && strings.Contains(f.Error, a.Status.Message)
}

// localDiskCapacity finds the node item for the data dir's disk, only when it is at least as severe.
func localDiskCapacity(feed []apiclient.AttentionFeedItem, severity string) (apiclient.AttentionFeedItem, bool) {
	for _, f := range feed {
		if f.Kind == KindNodeCapacity && f.Subject == localNodeSubject && f.Params["cause"] == "disk" &&
			severityRank(f.Severity) <= severityRank(severity) {
			return f, true
		}
	}
	return apiclient.AttentionFeedItem{}, false
}

// dropCovered removes repeats whose covering item is still listed, so muting that one brings them back.
func dropCovered(items []Item) []Item {
	listed := make(map[string]bool, len(items))
	for _, it := range items {
		listed[it.ID] = true
	}
	out := make([]Item, 0, len(items))
	for _, it := range items {
		if it.coveredBy == "" || !listed[it.coveredBy] {
			out = append(out, it)
		}
	}
	return out
}

// Build mirrors web/src/lib/attention.ts: disk pressure, failing apps,
// recent failed deploys, offline nodes, bad certificates, and doctor
// warnings or failures, critical first. One failure is listed once.
func Build(in Input) []Item {
	return dropCovered(buildAll(in))
}

func buildAll(in Input) []Item {
	items := []Item{}
	if it, ok := diskItem(in.Status); ok {
		if f, covered := localDiskCapacity(in.Feed, it.Severity); covered {
			it.coveredBy = fromFeed(f).ID
		}
		items = append(items, it)
	}
	for _, f := range in.Failed {
		detail := f.Error
		if detail == "" {
			detail = "deploy failed"
		}
		items = append(items, newItem(Critical, "deploy", f.ServiceName, detail))
	}
	for _, a := range in.Apps {
		if a.Status.Variant != "destructive" {
			continue
		}
		it := appItem(a)
		for _, f := range in.Failed {
			if sameDeployFailure(a, f) {
				it.coveredBy = newItem(Critical, "deploy", f.ServiceName, "").ID
			}
		}
		items = append(items, it)
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	items = append(items, deviceLoginItems(in.Devices, now)...)
	items = append(items, approvalItems(in.Approvals)...)
	items = append(items, deviceLoginResolvedItems(in.Resolved, now)...)
	for _, f := range in.Feed {
		items = append(items, fromFeed(f))
	}
	for _, n := range in.Nodes {
		if n.StatusReason == "enrolled_never_connected" {
			items = append(items, newItem(Warning, "node_enroll", n.Name, "joined but never connected: check the agent's logs and that it can reach the control plane"))
		}
		if n.Status == "offline" {
			detail := "never reported in"
			if n.LastSeenAt != nil {
				detail = "last seen " + n.LastSeenAt.Format("2006-01-02 15:04 MST")
			}
			items = append(items, newItem(Critical, "node", n.Name, detail))
		}
		if f := n.Failure; f != nil {
			items = append(items, nodeFailureItem(n, f))
		}
		items = append(items, nodeAgentItems(n, now)...)
	}
	for _, c := range in.Certs {
		if c.ExpiryClass != ClassIncident {
			continue
		}
		switch c.Status {
		case "expired":
			items = append(items, newItem(Critical, "certificate", c.Domain, "expired "+c.NotAfter.Format("2006-01-02")+acmeReason(c)))
		case "expiring_soon":
			items = append(items, newItem(Warning, "certificate", c.Domain, "expires "+c.NotAfter.Format("2006-01-02")+acmeReason(c)))
		}
		if c.Status == "healthy" && c.ACMEFailure != nil {
			items = append(items, newItem(Warning, "cert_renewal", c.Domain, "last renewal failed, certificate expires "+c.NotAfter.Format("2006-01-02")+"; retrying with backoff"+acmeReason(c)))
		}
		if c.Renewal == "stalled" && c.Status != "expired" {
			items = append(items, newItem(Warning, "cert_renewal", c.Domain, "renewal looks stalled, certificate expires "+c.NotAfter.Format("2006-01-02")+acmeReason(c)))
		}
	}
	for _, c := range in.Certs {
		switch c.OCSPStatus {
		case "revoked":
			items = append(items, newItem(Critical, "certificate_revoked", c.Domain, "the CA reports this certificate revoked (OCSP); request a new certificate"))
		case "stale":
			items = append(items, newItem(Warning, "certificate_ocsp", c.Domain, "the stored OCSP staple is past its next update; Caddy should refresh it, check outbound access to the CA"))
		}
	}
	for _, c := range in.Doctor.Checks {
		switch c.Status {
		case "fail":
			it := newItem(Critical, "doctor", c.Name, c.Message)
			it.Params = codeParams(c.Code)
			it.Tier, it.Group = Assess(Signal{Kind: c.Code, Severity: Critical, Status: c.Status, Class: ClassIncident, Message: c.Message})
			items = append(items, it)
		case "warn":
			it := newItem(Warning, "doctor", c.Name, c.Message)
			it.Params = codeParams(c.Code)
			it.Class = DoctorClass(c.Code, c.Status)
			it.Tier, it.Group = Assess(Signal{Kind: c.Code, Severity: Warning, Status: c.Status, Class: it.Class, Message: c.Message})
			items = append(items, it)
		}
	}
	if in.Updates.UpdateAvailable {
		latest := "a newer release"
		if in.Updates.LatestVersion != nil {
			latest = *in.Updates.LatestVersion
		}
		items = append(items, newItem(Warning, "update", "control plane", latest+" is available (running "+in.Updates.CurrentVersion+")"))
	}
	for i := range items {
		stamp(&items[i])
		items[i].Command = commandFor(items[i])
	}
	sort.SliceStable(items, func(i, j int) bool {
		si, sj := severityRank(items[i].Severity), severityRank(items[j].Severity)
		if si != sj {
			return si < sj
		}
		return kindRank(items[i].Kind) < kindRank(items[j].Kind)
	})
	return items
}

// Collect gathers every source the caller's token may read and returns the
// attention items. A source that fails or is forbidden drops only its own
// items; it fails only when no source answered at all.
func Collect(ctx context.Context, client *apiclient.Client) ([]Item, error) {
	items, _, err := CollectReport(ctx, client)
	return items, err
}

// CollectReport is Collect that also returns the sources it could not read, for callers that act on
// the list and must not treat a partial one as complete.
func CollectReport(ctx context.Context, client *apiclient.Client) (items []Item, unread []error, err error) {
	var in Input
	answered := 0
	var firstErr error
	note := func(what string, err error) {
		if err == nil {
			answered++
			return
		}
		err = fmt.Errorf("%s: %w", what, err)
		unread = append(unread, err)
		if firstErr == nil {
			firstErr = err
		}
	}
	missed := func(what string, err error) {
		if err != nil {
			unread = append(unread, fmt.Errorf("%s: %w", what, err))
		}
	}
	in.Apps, err = client.ListAppStatuses(ctx)
	note("list apps", err)
	in.Nodes, err = client.ListNodes(ctx)
	note("list nodes", err)
	in.Certs, err = client.ListCertificates(ctx)
	note("list certificates", err)
	in.Doctor, err = client.GetSystemDoctor(ctx)
	note("get system doctor report", err)
	in.Feed, err = client.GetAttentionFeed(ctx)
	note("get attention feed", err)
	if answered == 0 {
		return nil, unread, firstErr
	}
	in.Failed, err = client.ListFailedDeploys(ctx, "24h")
	missed("list failed deploys", err)
	in.Status, err = client.GetSystemStatus(ctx)
	missed("get system status", err)
	in.Updates, err = client.GetUpdates(ctx)
	missed("get updates", err)
	in.Approvals, err = client.ListDeployApprovals(ctx, "pending", "")
	missed("list deploy approvals", err)
	if activity, aerr := client.ListDeviceActivity(ctx); aerr == nil {
		in.Devices, in.Resolved = splitActivity(activity)
	} else {
		in.Devices, err = client.ListPendingDeviceLogins(ctx)
		missed("list device logins", err)
	}
	// Silences go first, so muting the covering item does not hide the other one.
	items = dropCovered(dropSilenced(ctx, client, buildAll(in)))
	markFixable(ctx, client, items)
	markDoctorFixes(ctx, client, items)
	return items, unread, nil
}

func splitActivity(activity []apiclient.DeviceActivity) (waiting []apiclient.DevicePendingLogin, resolved []apiclient.DeviceActivity) {
	for _, a := range activity {
		if a.State == apiclient.DeviceLoginWaiting {
			waiting = append(waiting, apiclient.DevicePendingLogin{
				ClientName: a.ClientName, RequesterIP: a.RequesterIP, UserAgent: a.UserAgent,
				CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt,
			})
			continue
		}
		resolved = append(resolved, a)
	}
	return waiting, resolved
}

const (
	envDiagnoseLimit     = "APP_ATTENTION_DIAGNOSE_LIMIT"
	defaultDiagnoseLimit = 10
)

// markFixable flags deploy and app items whose diagnosis has a patch fix.
// It asks about at most APP_ATTENTION_DIAGNOSE_LIMIT distinct apps, and a
// failed lookup just leaves the item unflagged.
func markFixable(ctx context.Context, client *apiclient.Client, items []Item) {
	limit := defaultDiagnoseLimit
	if n, err := strconv.Atoi(os.Getenv(envDiagnoseLimit)); err == nil && n >= 0 {
		limit = n
	}
	fixable := map[string]bool{}
	asked := map[string]bool{}
	for i := range items {
		it := &items[i]
		if it.Kind != "deploy" && it.Kind != "app" {
			continue
		}
		if !asked[it.Subject] {
			if len(asked) >= limit {
				continue
			}
			asked[it.Subject] = true
			if d, err := client.DiagnoseApp(ctx, it.Subject, ""); err == nil {
				fixable[it.Subject] = d.Fixable
			}
		}
		it.Fixable = fixable[it.Subject]
	}
}

// dropSilenced removes items an operator muted. A failed lookup keeps every item.
func dropSilenced(ctx context.Context, client *apiclient.Client, items []Item) []Item {
	silences, err := client.ListIssueSilences(ctx)
	if err != nil || len(silences) == 0 {
		return items
	}
	return FilterSilenced(items, silences, time.Now())
}

// FilterSilenced drops items an active silence covers.
func FilterSilenced(items []Item, silences []apiclient.IssueSilenceResource, now time.Time) []Item {
	out := make([]Item, 0, len(items))
	for _, it := range items {
		muted := false
		for _, s := range silences {
			if s.IssueKey == it.ID && !s.Expired && (s.Until == nil || now.Before(*s.Until)) {
				muted = true
				break
			}
		}
		if !muted {
			out = append(out, it)
		}
	}
	return out
}
