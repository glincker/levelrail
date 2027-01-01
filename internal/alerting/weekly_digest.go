package alerting

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/platformreceipt"
	"github.com/glincker/levelrail/internal/sincehealthy"
	"github.com/glincker/levelrail/internal/store"
)

// WeeklyFacts is one week of platform activity, gathered from data the control plane already keeps.
type WeeklyFacts struct {
	Since, Until     time.Time
	Apps             int
	Deploys          int
	DeploysFailed    int
	Restarts         []NamedCount
	CertsExpiring    []NamedCount // Count is days left
	BackupsOK        int
	BackupsFailed    int
	DiskWorstPercent float64
	DiskWorstNode    string
	// AdvisorFindings and AdvisorReclaimMB are the dry-run right-sizing totals, zero when none.
	AdvisorFindings  int
	AdvisorReclaimMB int64
	// DriftKnown is set when drift checks were read; DriftedStacks names the ones that differ.
	DriftKnown    bool
	StacksChecked int
	DriftedStacks []string
	// CostLabel is empty when no cost estimate was made; unsized apps are not priced.
	CostLabel    string
	CostUSD      float64
	CostApps     int
	CostUnpriced int
	Servers      int
	ServersDown  []string
	// MovesKnown and DrillsKnown separate "none this week" from "not read".
	MovesKnown   bool
	MovesOK      int
	MovesFailed  int
	MovesRunning int
	DrillsKnown  bool
	DrillsPassed int
	// DrillsFailed names each resource whose restore drill failed.
	DrillsFailed []string
	// WarningsKnown is set when warning history was read.
	WarningsKnown                    bool
	WarningsOpened, WarningsResolved int
	WarningsOpen                     []string
	// DashboardURL is the public base URL, empty when none is configured.
	DashboardURL string
	// Receipt is nil when it was not read; Changed lists troubled apps with recorded changes.
	Receipt *platformreceipt.Receipt
	Changed []AppChanges
}

// WarningSource reads server warning history.
type WarningSource interface {
	AttentionWeek(ctx context.Context, since time.Time, top int) (opened, resolved int, open []store.AttentionEpisode, err error)
}

// digestTopWarnings is how many open warnings the digest names.
const digestTopWarnings = 5

// MoveSource reads app and database moves between servers, newest first.
type MoveSource interface {
	ListNodeMoves(ctx context.Context, f store.NodeMoveFilter) ([]store.NodeMove, error)
}

// DrillSource reads restore drills, newest first.
type DrillSource interface {
	ListBackupDrills(ctx context.Context, serviceName, volumeName, databaseName string, limit int) ([]store.BackupDrill, error)
}

// DriftSource reads the latest drift check of each stack.
type DriftSource interface {
	ListStacks(ctx context.Context) ([]store.StackRecord, error)
	ListStackDrift(ctx context.Context) ([]store.StackDrift, error)
}

// NamedCount is a label with a number, used for restarts per app and days left per certificate.
type NamedCount struct {
	Name  string
	Count int
}

// WeeklySources are the existing readers the digest builds on; any nil source leaves its section out.
type WeeklySources struct {
	Services ServiceLister
	Attempts interface {
		ListDeployAttempts(ctx context.Context, serviceName string) ([]store.DeployAttempt, error)
	}
	Databases DatabaseLister
	Backups   DatabaseBackupSource
	Certs     CertSource
	Nodes     NodeSource
	Metrics   MetricsSource
	Tracker   *RestartTracker
	// Advisor returns the right-sizing finding count and reclaimable MiB; nil or ok=false leaves the section out.
	Advisor func(ctx context.Context) (findings int, reclaimMB int64, ok bool)
	Drift   DriftSource
	Moves   MoveSource
	Drills  DrillSource
	// Warnings adds opened, resolved and still open server warnings.
	Warnings WarningSource
	// Price returns the monthly USD of declared limits under CostLabel; nil leaves the cost section out.
	Price     func(app string, nanoCPUs, memoryBytes int64) float64
	CostLabel string
	// CertWarnDays lists certificates expiring within this many days.
	CertWarnDays int
	Logger       *slog.Logger
	// Previews leaves pull request previews out of the app and database figures; cost still counts them.
	Previews PreviewScopeSource
	// DashboardURL returns the public base URL; nil or empty leaves the link out.
	DashboardURL func(ctx context.Context) string
	// Receipt and SinceHealthy read what the platform did and what changed on one app; nil leaves the section out.
	Receipt      func(ctx context.Context, from, to time.Time) (platformreceipt.Receipt, error)
	SinceHealthy func(ctx context.Context, app string) (sincehealthy.Result, error)
}

// CollectWeeklyFacts reads one week ending at now. A failing section is logged and skipped so one bad source never blocks the mail.
func CollectWeeklyFacts(ctx context.Context, src WeeklySources, now time.Time) WeeklyFacts {
	logger := src.Logger
	if logger == nil {
		logger = slog.Default()
	}
	f := WeeklyFacts{Since: now.Add(-7 * 24 * time.Hour), Until: now}
	if src.DashboardURL != nil {
		f.DashboardURL = strings.TrimRight(strings.TrimSpace(src.DashboardURL(ctx)), "/")
	}
	if src.Warnings != nil {
		opened, resolved, open, err := src.Warnings.AttentionWeek(ctx, f.Since, digestTopWarnings)
		if err != nil {
			logger.Warn("weekly digest: read warnings failed", slog.String("error", err.Error()))
		} else {
			f.WarningsKnown, f.WarningsOpened, f.WarningsResolved = true, opened, resolved
			for _, e := range open {
				f.WarningsOpen = append(f.WarningsOpen, RedactDeliveryError(e.Title))
			}
		}
	}
	previews := loadPreviewScope(ctx, src.Previews, logger)
	var troubled []string
	if src.Services != nil {
		svcs, err := src.Services.ListDesiredServices(ctx)
		if err != nil {
			logger.Warn("weekly digest: list apps failed", slog.String("error", err.Error()))
		}
		if err == nil {
			addDigestCost(&f, svcs, src)
		}
		svcs = withoutServices(svcs, previews.Services)
		f.Apps = len(svcs)
		for _, s := range svcs {
			if src.Attempts != nil {
				total, failed, err := countDeploysSince(ctx, src, s.Name, f.Since)
				if err != nil {
					continue
				}
				f.Deploys += total
				f.DeploysFailed += failed
				if failed > 0 {
					troubled = append(troubled, s.Name)
				}
			}
			if src.Tracker != nil {
				if n := src.Tracker.CountSince(s.Name, f.Since); n > 0 {
					f.Restarts = append(f.Restarts, NamedCount{Name: s.Name, Count: n})
					if !slices.Contains(troubled, s.Name) {
						troubled = append(troubled, s.Name)
					}
				}
			}
		}
	}
	sort.Slice(f.Restarts, func(i, j int) bool { return f.Restarts[i].Count > f.Restarts[j].Count })
	if src.Databases != nil && src.Backups != nil {
		dbs, err := src.Databases.ListDesiredDatabases(ctx)
		if err != nil {
			logger.Warn("weekly digest: list databases failed", slog.String("error", err.Error()))
		}
		for _, d := range withoutDatabases(dbs, previews.Databases) {
			hist, err := src.Backups.ListBackupHistory(ctx, d.Name, 50, nil)
			if err != nil {
				continue
			}
			for _, h := range hist {
				if at, err := time.Parse(time.RFC3339, h.StartedAt); err == nil && at.Before(f.Since) {
					continue
				}
				switch h.Status {
				case store.BackupStatusSucceeded:
					f.BackupsOK++
				case store.BackupStatusFailed:
					f.BackupsFailed++
				}
			}
		}
	}
	if src.Certs != nil {
		warn := src.CertWarnDays
		if warn <= 0 {
			warn = 30
		}
		certs, err := ListCertificates(ctx, src.Certs, time.Duration(warn)*24*time.Hour, now, logger)
		if err != nil {
			logger.Warn("weekly digest: list certificates failed", slog.String("error", err.Error()))
		}
		for _, c := range certs {
			if c.Internal {
				continue
			}
			if days := int(c.NotAfter.Sub(now).Hours() / 24); days <= warn {
				f.CertsExpiring = append(f.CertsExpiring, NamedCount{Name: c.Domain, Count: days})
			}
		}
		sort.Slice(f.CertsExpiring, func(i, j int) bool { return f.CertsExpiring[i].Count < f.CertsExpiring[j].Count })
	}
	if src.Nodes != nil {
		addDigestServers(ctx, &f, src, now, logger)
	}
	if src.Moves != nil {
		if err := addDigestMoves(ctx, &f, src.Moves); err != nil {
			logger.Warn("weekly digest: list moves failed", slog.String("error", err.Error()))
		}
	}
	if src.Drills != nil {
		if err := addDigestDrills(ctx, &f, src.Drills); err != nil {
			logger.Warn("weekly digest: list restore drills failed", slog.String("error", err.Error()))
		}
	}
	if src.Advisor != nil {
		if n, mb, ok := src.Advisor(ctx); ok {
			f.AdvisorFindings, f.AdvisorReclaimMB = n, mb
		}
	}
	if src.Drift != nil {
		if err := addDigestDrift(ctx, &f, src.Drift); err != nil {
			logger.Warn("weekly digest: read drift failed", slog.String("error", err.Error()))
		}
	}
	addDigestChanges(ctx, &f, src, troubled, logger)
	return f
}

// digestAttemptPage is the page size of countDeploysSince; it changes cost, never counts.
const digestAttemptPage = 20

// countDeploysSince counts an app's attempts from since on, reading pages when the store offers them.
func countDeploysSince(ctx context.Context, src WeeklySources, name string, since time.Time) (total, failed int, err error) {
	// count reports false at the first attempt older than the window.
	count := func(attempts []store.DeployAttempt) bool {
		for _, a := range attempts {
			if a.StartedAt.Before(since) {
				return false
			}
			total++
			if a.Status == store.DeployAttemptStatusFailed {
				failed++
			}
		}
		return true
	}
	pager, ok := src.Attempts.(interface {
		ListDeployAttemptsPage(ctx context.Context, serviceName string, after *store.DeployAttemptKey, limit int) ([]store.DeployAttempt, error)
	})
	if !ok {
		all, err := src.Attempts.ListDeployAttempts(ctx, name)
		if err != nil {
			return 0, 0, err
		}
		count(all)
		return total, failed, nil
	}
	var after *store.DeployAttemptKey
	for {
		page, err := pager.ListDeployAttemptsPage(ctx, name, after, digestAttemptPage)
		if err != nil {
			return 0, 0, err
		}
		if !count(page) || len(page) < digestAttemptPage {
			return total, failed, nil
		}
		key := store.KeyOf(page[len(page)-1])
		after = &key
	}
}

func addDigestServers(ctx context.Context, f *WeeklyFacts, src WeeklySources, now time.Time, logger *slog.Logger) {
	nodes, err := src.Nodes.ListNodes(ctx)
	if err != nil {
		logger.Warn("weekly digest: list nodes failed", slog.String("error", err.Error()))
		return
	}
	f.Servers = len(nodes)
	for _, n := range nodes {
		name := n.Name
		if name == "" {
			name = n.ID
		}
		if n.Status == store.NodeStatusOffline {
			f.ServersDown = append(f.ServersDown, name)
		}
		if src.Metrics == nil {
			continue
		}
		pct, have, _ := evaluateNodeDiskSpaceForNode(ctx, src.Metrics, "weekly-digest", n, 101, now.Add(-diskSpaceLookback), now, logger)
		if have && pct > f.DiskWorstPercent {
			f.DiskWorstPercent, f.DiskWorstNode = pct, name
		}
	}
	sort.Strings(f.ServersDown)
}

// inWeek keeps rows with an unreadable timestamp out of the counts.
func inWeek(startedAt string, since time.Time) bool {
	at, err := time.Parse(time.RFC3339, startedAt)
	return err == nil && !at.Before(since)
}

func addDigestMoves(ctx context.Context, f *WeeklyFacts, src MoveSource) error {
	moves, err := src.ListNodeMoves(ctx, store.NodeMoveFilter{})
	if err != nil {
		return err
	}
	f.MovesKnown = true
	for _, m := range moves {
		if !inWeek(m.StartedAt, f.Since) {
			continue
		}
		switch m.Status {
		case store.NodeMoveStatusSucceeded:
			f.MovesOK++
		case store.NodeMoveStatusFailed, store.NodeMoveStatusRolledBack:
			f.MovesFailed++
		case store.NodeMoveStatusRunning:
			f.MovesRunning++
		}
	}
	return nil
}

func addDigestDrills(ctx context.Context, f *WeeklyFacts, src DrillSource) error {
	drills, err := src.ListBackupDrills(ctx, "", "", "", math.MaxInt32)
	if err != nil {
		return err
	}
	f.DrillsKnown = true
	for _, d := range drills {
		if !inWeek(d.StartedAt, f.Since) {
			continue
		}
		switch d.Status {
		case store.DrillStatusPassed:
			f.DrillsPassed++
		case store.DrillStatusFailed:
			name := d.DatabaseName
			if name == "" {
				name = d.ServiceName + "/" + d.VolumeName
			}
			f.DrillsFailed = append(f.DrillsFailed, name)
		}
	}
	sort.Strings(f.DrillsFailed)
	return nil
}

// addDigestCost prices declared limits with the injected rate card.
func addDigestCost(f *WeeklyFacts, svcs []store.DesiredService, src WeeklySources) {
	if src.Price == nil {
		return
	}
	f.CostLabel = src.CostLabel
	for _, s := range svcs {
		if s.Resources == nil || s.Resources.NanoCPUs <= 0 || s.Resources.MemoryBytes <= 0 {
			f.CostUnpriced++
			continue
		}
		n := int64(max(s.Replicas, 1))
		f.CostUSD += src.Price(s.Name, n*s.Resources.NanoCPUs, n*s.Resources.MemoryBytes)
		f.CostApps++
	}
}

func addDigestDrift(ctx context.Context, f *WeeklyFacts, src DriftSource) error {
	stacks, err := src.ListStacks(ctx)
	if err != nil {
		return err
	}
	checks, err := src.ListStackDrift(ctx)
	if err != nil {
		return err
	}
	names := make(map[string]string, len(stacks))
	for _, s := range stacks {
		names[s.ID] = s.Name
	}
	f.DriftKnown = true
	for _, d := range checks {
		name, ok := names[d.StackID]
		if !ok {
			continue
		}
		f.StacksChecked++
		if d.Status == store.StackDriftDrifted {
			f.DriftedStacks = append(f.DriftedStacks, name)
		}
	}
	sort.Strings(f.DriftedStacks)
	return nil
}

// RenderWeeklyDigest returns the subject, plain text and HTML bodies. The plain text is what the mail carries today and what the CLI preview prints.
func RenderWeeklyDigest(f WeeklyFacts) (subject, text, htmlBody string) {
	subject = fmt.Sprintf("Weekly summary for %s", f.Until.UTC().Format("2006-01-02"))
	lines := []string{
		fmt.Sprintf("Apps: %d", f.Apps),
		fmt.Sprintf("Deploys: %d (%d failed)", f.Deploys, f.DeploysFailed),
		fmt.Sprintf("Backups: %d succeeded, %d failed", f.BackupsOK, f.BackupsFailed),
	}
	switch {
	case f.Servers == 0:
	case len(f.ServersDown) == 0:
		lines = append(lines, fmt.Sprintf("Servers: %d, none offline", f.Servers))
	default:
		lines = append(lines, fmt.Sprintf("Servers: %d, %d offline: %s", f.Servers, len(f.ServersDown), strings.Join(f.ServersDown, ", ")))
	}
	switch {
	case !f.MovesKnown:
	case f.MovesOK+f.MovesFailed+f.MovesRunning == 0:
		lines = append(lines, "Moves between servers: none")
	default:
		lines = append(lines, fmt.Sprintf("Moves between servers: %d succeeded, %d failed, %d still running", f.MovesOK, f.MovesFailed, f.MovesRunning))
	}
	switch {
	case !f.DrillsKnown:
	case f.DrillsPassed == 0 && len(f.DrillsFailed) == 0:
		lines = append(lines, "Restore proof: no restore drill finished this week")
	case len(f.DrillsFailed) == 0:
		lines = append(lines, fmt.Sprintf("Restore proof: %d drills passed, none failed", f.DrillsPassed))
	default:
		lines = append(lines, fmt.Sprintf("Restore proof: %d drills passed, %d failed: %s", f.DrillsPassed, len(f.DrillsFailed), strings.Join(f.DrillsFailed, ", ")))
	}
	if f.DiskWorstNode != "" {
		lines = append(lines, fmt.Sprintf("Disk: highest use %.0f%% on %s", f.DiskWorstPercent, f.DiskWorstNode))
	} else {
		lines = append(lines, "Disk: no readings")
	}
	if len(f.Restarts) == 0 {
		lines = append(lines, "Restarts: none")
	} else {
		parts := make([]string, 0, len(f.Restarts))
		for _, r := range f.Restarts {
			parts = append(parts, fmt.Sprintf("%s %d", r.Name, r.Count))
		}
		lines = append(lines, "Restarts: "+strings.Join(parts, ", "))
	}
	if len(f.CertsExpiring) == 0 {
		lines = append(lines, "Certificates: none expiring soon")
	} else {
		parts := make([]string, 0, len(f.CertsExpiring))
		for _, c := range f.CertsExpiring {
			parts = append(parts, fmt.Sprintf("%s in %d days", c.Name, c.Count))
		}
		lines = append(lines, "Certificates expiring: "+strings.Join(parts, ", "))
	}
	if f.WarningsKnown {
		lines = append(lines, fmt.Sprintf("Server warnings: %d opened, %d resolved", f.WarningsOpened, f.WarningsResolved))
		if len(f.WarningsOpen) > 0 {
			lines = append(lines, "Still open: "+strings.Join(f.WarningsOpen, ", "))
		}
	}
	if f.AdvisorFindings > 0 {
		lines = append(lines, fmt.Sprintf("Right-sizing (dry run, nothing applied): %d suggestions, %d MB reclaimable", f.AdvisorFindings, f.AdvisorReclaimMB))
	}
	switch {
	case !f.DriftKnown || f.StacksChecked == 0:
	case len(f.DriftedStacks) == 0:
		lines = append(lines, fmt.Sprintf("Config drift: none in %d checked stacks", f.StacksChecked))
	default:
		lines = append(lines, fmt.Sprintf("Config drift: %d of %d checked stacks differ: %s", len(f.DriftedStacks), f.StacksChecked, strings.Join(f.DriftedStacks, ", ")))
	}
	if f.CostLabel != "" && f.CostApps+f.CostUnpriced > 0 {
		lines = append(lines, fmt.Sprintf("Estimated monthly cost (%s reference rates, not a bill): %.2f USD for %d apps, %d without limits not priced", f.CostLabel, f.CostUSD, f.CostApps, f.CostUnpriced))
	}
	if line := receiptLine(f.Receipt); line != "" {
		lines = append(lines, line)
	}
	lines = append(lines, changeLines(f.Changed)...)
	if f.DashboardURL != "" {
		lines = append(lines, "Open: "+f.DashboardURL+"/status")
	}
	head := fmt.Sprintf("Week of %s to %s", f.Since.UTC().Format("2006-01-02"), f.Until.UTC().Format("2006-01-02"))
	text = head + "\n\n" + strings.Join(lines, "\n") + "\n"
	var b strings.Builder
	b.WriteString("<h2>" + html.EscapeString(head) + "</h2><ul>")
	for _, l := range lines {
		b.WriteString("<li>" + html.EscapeString(l) + "</li>")
	}
	b.WriteString("</ul>")
	return subject, text, b.String()
}

// DigestMailer sends the digest; the second result is false when no email provider is configured.
type DigestMailer interface {
	Configured(ctx context.Context) bool
	Send(ctx context.Context, to, subject, body string) error
}

// WeeklyDigest decides when the weekly mail is due and sends it only when email is configured.
type WeeklyDigest struct {
	Sources   WeeklySources
	Mailer    DigestMailer
	Schedule  func(ctx context.Context) (weekday, hour int, on bool)
	Recipient func(ctx context.Context) string
	// Last and SetLast persist the last send day so a restart inside the due hour does not resend.
	Last    func(ctx context.Context) string
	SetLast func(ctx context.Context, day string)
	Logger  *slog.Logger
}

// Due reports whether now falls in the scheduled hour and the week's mail was not already sent today.
func (w *WeeklyDigest) Due(ctx context.Context, now time.Time) bool {
	wd, hour, on := w.Schedule(ctx)
	now = now.UTC()
	return on && int(now.Weekday()) == wd && now.Hour() == hour && w.Last(ctx) != now.Format("2006-01-02")
}

// Tick sends the digest when due. Without a configured mailer or recipient nothing is sent and nothing fails.
func (w *WeeklyDigest) Tick(ctx context.Context, now time.Time) {
	if !w.Due(ctx, now) || w.Mailer == nil || !w.Mailer.Configured(ctx) {
		return
	}
	to := w.Recipient(ctx)
	if to == "" {
		return
	}
	_, text, _ := RenderWeeklyDigest(CollectWeeklyFacts(ctx, w.Sources, now))
	subject, _, _ := RenderWeeklyDigest(WeeklyFacts{Until: now})
	if err := w.Mailer.Send(ctx, to, subject, text); err != nil {
		if w.Logger != nil {
			w.Logger.Warn("weekly digest send failed", slog.String("error", err.Error()))
		}
		return
	}
	w.SetLast(ctx, now.UTC().Format("2006-01-02"))
}
