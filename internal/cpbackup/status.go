package cpbackup

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

// WarningMasterKeyMissing is the status warning for a master key generated over existing secrets.
const WarningMasterKeyMissing = "master_key_missing"

// Warning is one actionable finding about the DR setup.
type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Checklist is the guided setup progress.
type Checklist struct {
	DestinationChosen  bool `json:"destination_chosen"`
	RecipientSet       bool `json:"recipient_set"`
	EscrowAcknowledged bool `json:"escrow_acknowledged"`
	DrillPassed        bool `json:"drill_passed"`
}

// DrillStatus is the last drill outcome.
type DrillStatus struct {
	At         *time.Time `json:"at,omitempty"`
	OK         bool       `json:"ok"`
	Partial    bool       `json:"partial"`
	Detail     string     `json:"detail"`
	DurationMs int64      `json:"duration_ms"`
}

// Status is the disaster recovery state shown in the UI, CLI and doctor. It
// carries public recipients only, never key material.
type Status struct {
	Enabled                 bool        `json:"enabled"`
	Configured              bool        `json:"configured"`
	TargetID                string      `json:"target_id"`
	TargetName              string      `json:"target_name,omitempty"`
	InstallID               string      `json:"install_id"`
	Recipients              []string    `json:"recipients"`
	Schedule                string      `json:"schedule"`
	DrillSchedule           string      `json:"drill_schedule"`
	RetainDaily             int         `json:"retain_daily"`
	RetainWeekly            int         `json:"retain_weekly"`
	RetainMonthly           int         `json:"retain_monthly"`
	EscrowTargetID          string      `json:"escrow_target_id"`
	EscrowGeneratedAt       *time.Time  `json:"escrow_generated_at,omitempty"`
	EscrowAckedAt           *time.Time  `json:"escrow_acked_at,omitempty"`
	NextBackupAt            *time.Time  `json:"next_backup_at,omitempty"`
	NextDrillAt             *time.Time  `json:"next_drill_at,omitempty"`
	LastBackupAt            *time.Time  `json:"last_backup_at,omitempty"`
	LastBackupKey           string      `json:"last_backup_key,omitempty"`
	LastBackupError         string      `json:"last_backup_error,omitempty"`
	LastAttemptAt           *time.Time  `json:"last_attempt_at,omitempty"`
	LastDrill               DrillStatus `json:"last_drill"`
	DrillIdentityConfigured bool        `json:"drill_identity_configured"`
	BackupRunning           bool        `json:"backup_running"`
	DrillRunning            bool        `json:"drill_running"`
	Checklist               Checklist   `json:"checklist"`
	Warnings                []Warning   `json:"warnings"`
	// Readiness is off, stale, unproven or ready.
	Readiness string `json:"readiness"`
	// Copy is set only when a second destination is configured.
	Copy *CopyStatus `json:"copy,omitempty"`
	// IncludeCerts says whether backups carry the certificate store and ACME account.
	IncludeCerts bool `json:"include_certs"`
	// Certs sizes the live certificate store, so its share of each backup is visible.
	Certs *CertInfo `json:"certs,omitempty"`
	// Replica is set only when the opt-in continuous replica is running.
	Replica *ReplicaStatus `json:"replica,omitempty"`
}

// CopyStatus is the second destination's state: where it points, when the last copy landed and how far behind it is.
type CopyStatus struct {
	TargetID   string     `json:"target_id"`
	TargetName string     `json:"target_name,omitempty"`
	LastAt     *time.Time `json:"last_at,omitempty"`
	LastKey    string     `json:"last_key,omitempty"`
	LastError  string     `json:"last_error,omitempty"`
	// LagSeconds is how long the newest backup has gone without a copy, 0 when it has one.
	LagSeconds int64 `json:"lag_seconds"`
	Behind     bool  `json:"behind"`
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func nextAfter(expr string, last, now time.Time) *time.Time {
	sched, err := cronexpr.Parse(expr)
	if err != nil {
		return nil
	}
	from := last
	if from.IsZero() || from.Before(now.Add(-366*24*time.Hour)) {
		from = now
	}
	n := sched.Next(from)
	if n.IsZero() {
		return nil
	}
	return &n
}

func overdue(expr string, last, now time.Time, grace time.Duration) bool {
	if last.IsZero() {
		return false
	}
	sched, err := cronexpr.Parse(expr)
	if err != nil {
		return false
	}
	next := sched.Next(last)
	if next.IsZero() {
		return false
	}
	return now.After(next.Add(grace))
}

// Status assembles the current disaster recovery state.
func (s *Service) Status(ctx context.Context) (Status, error) {
	cfg, err := s.Store.GetCPDRSettings(ctx)
	if err != nil {
		return Status{}, fmt.Errorf("load settings: %w", err)
	}
	now := s.now().UTC()
	eff := s.effective(cfg)
	st := Status{
		Enabled: cfg.Enabled, Configured: cfg.TargetID != "" && len(cfg.Recipients) > 0,
		TargetID: cfg.TargetID, InstallID: cfg.InstallID, Recipients: nonNil(cfg.Recipients),
		Schedule: eff.Schedule, DrillSchedule: eff.DrillSchedule,
		RetainDaily: eff.Retention.Daily, RetainWeekly: eff.Retention.Weekly, RetainMonthly: eff.Retention.Monthly,
		EscrowTargetID: cfg.EscrowTargetID, EscrowGeneratedAt: timePtr(cfg.EscrowGeneratedAt), EscrowAckedAt: timePtr(cfg.EscrowAckedAt),
		LastBackupAt: timePtr(cfg.LastBackupAt), LastBackupKey: cfg.LastBackupKey, LastBackupError: cfg.LastBackupError,
		LastAttemptAt: timePtr(cfg.LastAttemptAt), DrillIdentityConfigured: len(s.DrillIdentities) > 0,
		BackupRunning: s.BackupRunning(), DrillRunning: s.DrillRunning(),
		LastDrill: DrillStatus{At: timePtr(cfg.LastDrillAt), OK: cfg.LastDrillOK, Partial: cfg.LastDrillPartial, Detail: cfg.LastDrillDetail, DurationMs: cfg.LastDrillMs},
		Warnings:  []Warning{},
	}
	if cfg.Enabled && st.Configured {
		st.NextBackupAt = nextAfter(eff.Schedule, cfg.LastBackupAt, now)
		st.NextDrillAt = nextAfter(eff.DrillSchedule, cfg.LastDrillAt, now)
	}
	st.Checklist = Checklist{
		DestinationChosen: cfg.TargetID != "", RecipientSet: len(cfg.Recipients) > 0,
		EscrowAcknowledged: !cfg.EscrowAckedAt.IsZero(),
		DrillPassed:        !cfg.LastDrillAt.IsZero() && cfg.LastDrillOK,
	}
	if cfg.TargetID != "" {
		if _, loc, err := s.Dest.Open(ctx, cfg.TargetID); err == nil {
			st.TargetName = loc.Name
		}
	}
	st.IncludeCerts = !cfg.ExcludeCerts
	st.Certs = s.liveCerts(ctx, !cfg.ExcludeCerts)
	st.Warnings = s.warnings(ctx, cfg, eff, now)
	if cfg.CopyTargetID != "" {
		st.Copy = s.copyStatus(ctx, cfg, now)
	}
	if s.Replica != nil && s.Replica.Interval > 0 {
		rs := s.Replica.Status()
		st.Replica = &rs
	}
	st.Readiness = s.readiness(cfg, eff, st.Configured, now)
	return st, nil
}

func nonNil(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func (s *Service) warnings(ctx context.Context, cfg store.CPDRSettings, eff Effective, now time.Time) []Warning {
	out := []Warning{}
	add := func(code, msg string) { out = append(out, Warning{Code: code, Message: msg}) }
	if s.MasterKeyMissing != nil && s.MasterKeyMissing(ctx) {
		add(WarningMasterKeyMissing, "Master key missing while secrets exist, secrets are unreadable. Stop the control plane and restore master.key or APP_MASTER_KEY from the escrow bundle.")
	}
	if cfg.TargetID == "" {
		add("no_destination", "Choose a storage destination for off-box backups.")
	}
	if len(cfg.Recipients) == 0 {
		add("no_recipients", "Add at least one age public key (recipient). Backups are encrypted to it, so only its private key can read them.")
	}
	if cfg.EscrowTargetID != "" && cfg.TargetID != "" {
		if same, err := s.sameBucket(ctx, cfg.TargetID, cfg.EscrowTargetID); err == nil && same {
			add("escrow_same_bucket", "The escrow destination is the same bucket as the backups. Anyone who can read that bucket gets both the backup and the key to it. Use a separate destination, or keep escrow offline.")
		}
	}
	if s.escrowStale(cfg) {
		add("escrow_stale", "The escrow bundle holds an older master key. Generate a new escrow bundle, and keep the older bundles until the backups taken under the old key have aged out.")
	}
	if !cfg.Enabled || cfg.TargetID == "" || len(cfg.Recipients) == 0 {
		return out
	}
	if p := s.copyProblem(cfg, now); p != "" {
		add("copy_behind", p)
	}
	if cfg.LastBackupError != "" {
		add("backup_failed", "The last off-box backup failed: "+cfg.LastBackupError)
	}
	if overdue(eff.Schedule, cfg.LastBackupAt, now, s.Opts.Grace) {
		add("backup_overdue", "The newest off-box backup is older than its schedule allows.")
	}
	switch {
	case cfg.EscrowGeneratedAt.IsZero():
		add("escrow_missing", "No escrow bundle has been generated. Without the master key a restored database cannot decrypt its secrets.")
	case cfg.EscrowAckedAt.IsZero():
		add("escrow_unacknowledged", "The escrow bundle was generated but not confirmed as stored offline.")
	}
	switch {
	case cfg.LastDrillAt.IsZero():
		add("no_drill", "No restore drill has run yet. An untested backup is a hope, not a backup.")
	case !cfg.LastDrillOK:
		add("drill_failed", "The last restore drill failed: "+cfg.LastDrillDetail)
	case cfg.LastDrillPartial:
		add("drill_partial", "Drills only verify checksums because no drill identity is configured, so decryption is untested.")
	}
	if overdue(eff.DrillSchedule, cfg.LastDrillAt, now, s.Opts.Grace) {
		add("drill_overdue", "The restore drill is overdue.")
	}
	return out
}

// escrowStale compares the escrowed key with the live one; bundles made before
// the fingerprint was recorded cannot be compared and are not flagged.
func (s *Service) escrowStale(cfg store.CPDRSettings) bool {
	if s.MasterFingerprint == nil || cfg.EscrowGeneratedAt.IsZero() || cfg.EscrowMasterFP == "" {
		return false
	}
	return cfg.EscrowMasterFP != s.MasterFingerprint()
}

func (s *Service) sameBucket(ctx context.Context, a, b string) (bool, error) {
	if a == b {
		return true, nil
	}
	_, la, err := s.Dest.Open(ctx, a)
	if err != nil {
		return false, err
	}
	_, lb, err := s.Dest.Open(ctx, b)
	if err != nil {
		return false, err
	}
	return la.SameBucket(lb), nil
}

// Problem returns a one-line description of what is wrong with the running
// off-box backups or drills, or "" when healthy or not enabled.
func (s *Service) Problem(now time.Time) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cfg, err := s.Store.GetCPDRSettings(ctx)
	if err != nil || !cfg.Enabled || cfg.TargetID == "" || len(cfg.Recipients) == 0 {
		return ""
	}
	eff := s.effective(cfg)
	switch {
	case cfg.LastBackupError != "":
		return "control plane off-box backup failed: " + cfg.LastBackupError
	case overdue(eff.Schedule, cfg.LastBackupAt, now, s.Opts.Grace):
		return "control plane off-box backup is overdue"
	case s.copyProblem(cfg, now) != "":
		return s.copyProblem(cfg, now)
	case s.replicaProblem(now) != "":
		return s.replicaProblem(now)
	case !cfg.LastDrillAt.IsZero() && !cfg.LastDrillOK:
		return "control plane restore drill failed: " + cfg.LastDrillDetail
	case overdue(eff.DrillSchedule, cfg.LastDrillAt, now, s.Opts.Grace):
		return "control plane restore drill is overdue"
	}
	return ""
}

// readiness gathers the facts the recovery judge reads.
func (s *Service) readiness(cfg store.CPDRSettings, eff Effective, configured bool, now time.Time) string {
	return core.Recovery().Readiness(core.RecoveryFacts{
		Enabled: cfg.Enabled && configured,
		Behind: cfg.LastBackupAt.IsZero() || cfg.LastBackupError != "" ||
			overdue(eff.Schedule, cfg.LastBackupAt, now, s.Opts.Grace) ||
			s.copyProblem(cfg, now) != "" || s.replicaProblem(now) != "",
		DrillPassed: !cfg.LastDrillAt.IsZero() && cfg.LastDrillOK && !cfg.LastDrillPartial &&
			!overdue(eff.DrillSchedule, cfg.LastDrillAt, now, s.Opts.Grace),
		EscrowStored: !cfg.EscrowAckedAt.IsZero() && !s.escrowStale(cfg),
	})
}

// replicaProblem reports changes the replica still lacks after one interval plus the grace.
func (s *Service) replicaProblem(now time.Time) string {
	if s.Replica == nil || s.Replica.Interval <= 0 {
		return ""
	}
	st := s.Replica.Status()
	if st.PendingSince == nil || now.Sub(*st.PendingSince) <= s.Replica.Interval+s.Opts.Grace {
		return ""
	}
	msg := "control plane replica is behind"
	if st.LastError != "" {
		msg += ": " + st.LastError
	}
	return msg
}

// DRProblem lets the stale-backup alert rule fire on off-box failures and failed drills.
func (s *Service) DRProblem(now time.Time) string { return s.Problem(now) }

// AlertSource adapts the local snapshot manager and the off-box service to the
// stale-backup alert rule: when off-box backups are enabled their age counts.
type AlertSource struct {
	Local *Manager
	Svc   *Service
	// LocalScheduled is false when scheduled local snapshots are switched off,
	// so their absence is not staleness.
	LocalScheduled bool
	// Scheduled, when set, is read on every check and wins over LocalScheduled.
	Scheduled func() bool
}

func (a AlertSource) scheduled() bool {
	if a.Scheduled != nil {
		return a.Scheduled()
	}
	return a.LocalScheduled
}

// Newest reports the newest off-box backup when enabled, else the newest local snapshot.
func (a AlertSource) Newest() (time.Time, bool, error) {
	if a.Svc != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if cfg, err := a.Svc.Store.GetCPDRSettings(ctx); err == nil && cfg.Enabled && cfg.TargetID != "" {
			return cfg.LastBackupAt, !cfg.LastBackupAt.IsZero(), nil
		}
	}
	if !a.scheduled() {
		return time.Time{}, false, nil
	}
	return a.Local.Newest()
}

// DRProblem forwards to the service.
func (a AlertSource) DRProblem(now time.Time) string {
	if a.Svc == nil {
		return ""
	}
	return a.Svc.Problem(now)
}

// ResolverDestinations adapts an objectstore.Resolver to Destinations.
type ResolverDestinations struct{ Resolver *objectstore.Resolver }

// Open resolves a stored destination to a client and its location.
func (d ResolverDestinations) Open(ctx context.Context, targetID string) (Bucket, Location, error) {
	c, t, err := d.Resolver.Client(ctx, targetID)
	if err != nil {
		return nil, Location{}, err
	}
	return c, Location{TargetID: t.ID, Name: t.Name, Endpoint: t.Endpoint, Bucket: t.Bucket}, nil
}
