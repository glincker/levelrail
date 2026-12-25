package supplychain

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/build"
)

// Store persists supply chain metadata; *SQLStore satisfies it.
type Store interface {
	GetSettings(ctx context.Context, app string) (Settings, error)
	// GetDefaultPolicy returns the saved halves of the instance default; unsaved halves are nil.
	GetDefaultPolicy(ctx context.Context) (DefaultPolicySaved, error)
	SaveDefaultPolicy(ctx context.Context, p DefaultPolicy, actor string, at time.Time) error
	// SaveSettings writes scan_enabled and scan_gate only and clears any override the new gate no longer allows.
	SaveSettings(ctx context.Context, s Settings) error
	// ArmOverride arms an override only while the stored gate is a blocking one with scanning on.
	ArmOverride(ctx context.Context, app, reason string, at time.Time) (bool, error)
	// ConsumeOverride returns and clears the armed override if it is newer than notBefore.
	ConsumeOverride(ctx context.Context, app string, notBefore time.Time) (string, bool, error)
	SaveRecord(ctx context.Context, r Record) error
	GetRecord(ctx context.Context, attemptID string) (Record, error)
	ListRecords(ctx context.Context, app string) ([]Record, error)
	ListAllRecords(ctx context.Context) ([]Record, error)
	RecordsByAttempt(ctx context.Context, ids []string) (map[string]Record, error)
	DeleteRecords(ctx context.Context, ids []string) error
	DeleteApp(ctx context.Context, app string) error
	// SaveException upserts by (app, vuln id) and returns the stored row.
	SaveException(ctx context.Context, e Exception) (Exception, error)
	DeleteException(ctx context.Context, app, id string) (bool, error)
	ListExceptions(ctx context.Context, app string) ([]Exception, error)
}

// Resolver answers questions about apps and their deploy attempts.
type Resolver interface {
	AppExists(ctx context.Context, app string) (bool, error)
	AttemptExists(ctx context.Context, attemptID string) (bool, error)
}

// Deps are the collaborators a Service needs.
type Deps struct {
	Store    Store
	Resolver Resolver
	Runner   Runner
	// DataDir is the platform data directory; SBOMs live in DataDir/supplychain.
	DataDir string
	// Namespace prefixes labels and names of scan containers (the brand short name).
	Namespace string
	Logger    *slog.Logger
	// Live reads runtime settings on each decision; nil falls back to the Config seeds.
	Live Live
	// Rescan enables scheduled rescans of serving releases; nil keeps them off.
	Rescan RescanStore
	// Search indexes packages and findings for fleet search; nil turns search off.
	Search SearchStore
	// Projects lets apps inherit a project gate; nil skips the project step.
	Projects ProjectPolicies
}

// Live is the runtime settings reader; *runtimesettings.Service satisfies it.
type Live interface {
	String(ctx context.Context, key string) string
	Int(ctx context.Context, key string) int
	Duration(ctx context.Context, key string) time.Duration
	Source(ctx context.Context, key string) string
}

// Service records SBOMs, scans them on demand and gates releases. It holds no
// goroutine while idle apart from the optional sweep ticker.
type Service struct {
	cfg  Config
	deps Deps
	log  *slog.Logger
	fs   *FileStore
	now  func() time.Time

	busy       atomic.Pointer[BusyGate]
	scanMu     sync.Mutex
	opMu       sync.Mutex
	settingsMu sync.Mutex
	backfillMu sync.Mutex
}

// Option customizes a Service.
type Option func(*Service)

// WithClock overrides the clock, for tests.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// New builds a Service.
func New(cfg Config, deps Deps, opts ...Option) *Service {
	log := deps.Logger
	if log == nil {
		log = slog.Default()
	}
	s := &Service{cfg: cfg, deps: deps, log: log, now: time.Now, fs: NewFileStore(filepath.Join(deps.DataDir, "supplychain"))}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Config returns the effective configuration.
func (s *Service) Config() Config { return s.cfg }

// BlockedError is returned to the deploy pipeline when the gate blocks a release.
// Code is one of the Code constants.
type BlockedError struct{ Reason, Code string }

func (e *BlockedError) Error() string { return "supply chain gate blocked this release: " + e.Reason }

// ErrNotEnabled means scanning is not enabled for the app.
var ErrNotEnabled = errors.New("supplychain: scanning is not enabled for this app")

// Settings returns the app's settings, or the default (off) when none exist.
func (s *Service) Settings(ctx context.Context, app string) (Settings, error) {
	return s.effectiveSettings(ctx, app)
}

// SettingsPatch changes the fields that are non-nil.
type SettingsPatch struct {
	Enabled *bool
	Gate    *string
}

// SaveSettings applies patch. A gate other than off requires scanning enabled.
func (s *Service) SaveSettings(ctx context.Context, app string, patch SettingsPatch) (Settings, error) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	cur, err := s.effectiveSettings(ctx, app)
	if err != nil {
		return Settings{}, err
	}
	if patch.Enabled != nil {
		cur.Enabled = *patch.Enabled
	}
	if patch.Gate != nil {
		mode, err := ParseGateMode(*patch.Gate)
		if err != nil {
			return Settings{}, err
		}
		cur.Gate = mode
	}
	if cur.Gate != GateOff && !cur.Enabled {
		return Settings{}, fmt.Errorf("%w: scan_gate %q needs scanning enabled", ErrInvalid, cur.Gate)
	}
	if err := s.deps.Store.SaveSettings(ctx, cur); err != nil {
		return Settings{}, err
	}
	return cur, nil
}

// ArmOverride lets the next blocked release of app through once, for reason.
func (s *Service) ArmOverride(ctx context.Context, app, reason string) (Settings, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Settings{}, fmt.Errorf("%w: override reason is required", ErrInvalid)
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	armed, err := s.deps.Store.ArmOverride(ctx, app, reason, s.now())
	if err != nil {
		return Settings{}, err
	}
	if !armed {
		return Settings{}, fmt.Errorf("%w: override only applies to a blocking scan_gate", ErrInvalid)
	}
	return s.deps.Store.GetSettings(ctx, app)
}

// AfterBuild is the deploy pipeline hook: it stores the build's SBOM and, when
// the app opted in, scans it and applies the gate. Only a gate block returns
// an error; every other failure is logged and the release proceeds.
func (s *Service) AfterBuild(ctx context.Context, app, attemptID string, att build.Attestations) error {
	if att.Incomplete {
		s.log.Warn("supplychain: attestation scan was incomplete, sbom or provenance may be missing", slog.String("app", app), slog.String("attempt_id", attemptID), slog.String("error", att.ScanError))
	}
	if len(att.SBOM) == 0 {
		return nil
	}
	// rec without an AttemptID is transient: it gates the release but is never persisted.
	rec := &Record{App: app}
	if attemptID != "" {
		stored, err := s.storeSBOM(ctx, app, attemptID, att)
		if err != nil {
			s.log.Warn("supplychain: record sbom failed", slog.String("app", app), slog.String("attempt_id", attemptID), slog.String("error", err.Error()))
		}
		if stored != nil {
			rec = stored
		}
	}
	settings, err := s.effectiveSettings(ctx, app)
	if err != nil {
		s.log.Warn("supplychain: load settings failed", slog.String("app", app), slog.String("error", err.Error()))
		return nil
	}
	if !s.cfg.Enabled || !settings.Enabled {
		return nil
	}
	scan, scanErr := s.scanAndStore(ctx, rec, att.SBOM)
	if scanErr != nil {
		s.log.Warn("supplychain: scan did not complete", slog.String("app", app), slog.String("attempt_id", attemptID), slog.String("error", scanErr.Error()))
	}
	return s.applyGate(ctx, settings, rec, scan, scanErr)
}

// errPartsNotScanned is why a multi-platform image has no scan result.
var errPartsNotScanned = errors.New("supplychain: the parts of a multi-platform image are not scanned")

// AfterUnscannedParts is the deploy hook for an image built for several CPU types, which has no SBOM.
// A blocking gate refuses it whatever the scan failure setting says; an armed override still lets it through.
func (s *Service) AfterUnscannedParts(ctx context.Context, app string) error {
	if !s.cfg.Enabled {
		return nil
	}
	settings, err := s.effectiveSettings(ctx, app)
	if err != nil {
		return fmt.Errorf("supplychain: load settings of %q: %w", app, err)
	}
	if !settings.Enabled {
		return nil
	}
	return s.decideGate(ctx, settings, &Record{App: app}, nil, errPartsNotScanned, true)
}

// persist saves rec unless it is transient.
func (s *Service) persist(ctx context.Context, rec Record) error {
	if rec.AttemptID == "" {
		return nil
	}
	return s.deps.Store.SaveRecord(ctx, rec)
}

func (s *Service) applyGate(ctx context.Context, settings Settings, rec *Record, scan *ScanSummary, scanErr error) error {
	return s.decideGate(ctx, settings, rec, scan, scanErr, s.failClosed(ctx))
}

func (s *Service) decideGate(ctx context.Context, settings Settings, rec *Record, scan *ScanSummary, scanErr error, failClosed bool) error {
	override := ""
	unknown := 0
	if scan != nil && failClosed {
		unknown = scan.Counts.Unknown
	}
	needsOverride := scan == nil && failClosed
	excepted, expired := s.exceptionsFor(ctx, rec.App, scan)
	scan = withoutExcepted(scan, excepted)
	if scan != nil {
		needsOverride = scan.Counts.Critical+unknown+gateHighCount(settings.Gate, scan) > 0
	}
	if settings.Gate.blocking() && needsOverride {
		reason, ok, err := s.deps.Store.ConsumeOverride(ctx, rec.App, s.now().Add(-s.cfg.OverrideTTL))
		if err != nil {
			s.log.Warn("supplychain: consume override failed", slog.String("app", rec.App), slog.String("error", err.Error()))
		} else if ok {
			override = reason
		}
	}
	d := DecideStrict(settings.Gate, scan, override, failClosed)
	if d.Code == CodeScanUnavailable && scanErr != nil {
		d.Reason += " (" + scanFailureCause(scanErr) + ")"
	}
	d.Reason = annotateExceptions(d.Reason, excepted, expired)
	rec.GateAction, rec.GateReason = d.Action, d.Reason
	if err := s.persist(ctx, *rec); err != nil {
		s.log.Warn("supplychain: save gate decision failed", slog.String("app", rec.App), slog.String("attempt_id", rec.AttemptID), slog.String("error", err.Error()))
	}
	if d.Blocked() {
		return &BlockedError{Reason: d.Reason, Code: d.Code}
	}
	return nil
}

func (s *Service) storeSBOM(ctx context.Context, app, attemptID string, att build.Attestations) (*Record, error) {
	if len(att.SBOM) == 0 {
		return nil, nil
	}
	format, pkgs, err := ParseSBOM(att.SBOM)
	if err != nil {
		return nil, err
	}
	if err := s.fs.Write(app, attemptID, att.SBOM); err != nil {
		return nil, err
	}
	rec := Record{
		AttemptID: attemptID, App: app, Summary: Summarize(format, pkgs), SBOMBytes: int64(len(att.SBOM)),
		HasProvenance: len(att.Provenance) > 0, GeneratedAt: s.now(),
	}
	if err := s.deps.Store.SaveRecord(ctx, rec); err != nil {
		_ = s.fs.Remove(app, attemptID)
		return nil, err
	}
	if err := s.indexPackages(ctx, app, attemptID, pkgs); err != nil {
		s.log.Warn("supplychain: index packages failed", slog.String("app", app), slog.String("attempt_id", attemptID), slog.String("error", err.Error()))
	} else if err := s.pruneApp(ctx, app); err != nil {
		s.log.Warn("supplychain: prune search index failed", slog.String("app", app), slog.String("error", err.Error()))
	}
	return &rec, nil
}

// scanAndStore runs the scanner and persists the outcome on rec.
func (s *Service) scanAndStore(ctx context.Context, rec *Record, sbom []byte) (*ScanSummary, error) {
	s.scanMu.Lock()
	sum, err := s.runScan(ctx, rec.AttemptID, sbom)
	s.scanMu.Unlock()
	rec.ScannedAt, rec.Scanner = s.now(), s.cfg.Scanner
	if err != nil {
		rec.ScanStatus, rec.ScanError, rec.Scan = ScanFailed, err.Error(), nil
		if serr := s.persist(ctx, *rec); serr != nil {
			s.log.Warn("supplychain: save scan failure failed", slog.String("attempt_id", rec.AttemptID), slog.String("error", serr.Error()))
		}
		return nil, err
	}
	rec.ScanStatus, rec.ScanError, rec.Scan = ScanOK, "", &sum
	if err := s.persist(ctx, *rec); err != nil {
		return &sum, fmt.Errorf("supplychain: save scan result: %w", err)
	}
	if err := s.indexFindings(ctx, rec.App, rec.AttemptID, rec.ScannedAt, &sum); err != nil {
		s.log.Warn("supplychain: index findings failed", slog.String("app", rec.App), slog.String("attempt_id", rec.AttemptID), slog.String("error", err.Error()))
	}
	return &sum, nil
}

// ScanNow scans one deployment's stored SBOM and records the result. It never
// changes a release that is already live.
func (s *Service) ScanNow(ctx context.Context, app, attemptID string) (Record, error) {
	if !s.cfg.Enabled {
		return Record{}, ErrDisabled
	}
	settings, err := s.effectiveSettings(ctx, app)
	if err != nil {
		return Record{}, err
	}
	if !settings.Enabled {
		return Record{}, ErrNotEnabled
	}
	rec, err := s.Get(ctx, app, attemptID)
	if err != nil {
		return Record{}, err
	}
	sbom, err := s.fs.Read(app, attemptID)
	if errors.Is(err, ErrNotFound) {
		return Record{}, ErrNoSBOM
	}
	if err != nil {
		return Record{}, err
	}
	if _, err := s.scanAndStore(ctx, &rec, sbom); err != nil {
		return rec, err
	}
	return rec, nil
}

// Get returns the record of one deployment of app.
func (s *Service) Get(ctx context.Context, app, attemptID string) (Record, error) {
	rec, err := s.deps.Store.GetRecord(ctx, attemptID)
	if err != nil {
		return Record{}, err
	}
	if rec.App != app {
		return Record{}, ErrNotFound
	}
	return rec, nil
}

// OpenSBOM returns the stored SBOM document of one deployment.
func (s *Service) OpenSBOM(ctx context.Context, app, attemptID string) ([]byte, Record, error) {
	rec, err := s.Get(ctx, app, attemptID)
	if err != nil {
		return nil, Record{}, err
	}
	data, err := s.fs.Read(app, attemptID)
	if errors.Is(err, ErrNotFound) {
		return nil, rec, ErrNoSBOM
	}
	return data, rec, err
}

// List returns app's records, newest first.
func (s *Service) List(ctx context.Context, app string) ([]Record, error) {
	return s.deps.Store.ListRecords(ctx, app)
}

// Lookup maps deploy attempt IDs to their records.
func (s *Service) Lookup(ctx context.Context, ids []string) (map[string]Record, error) {
	return s.deps.Store.RecordsByAttempt(ctx, ids)
}

// DeleteApp removes every record, file and setting of a deleted app.
func (s *Service) DeleteApp(ctx context.Context, app string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := s.deps.Store.DeleteApp(ctx, app); err != nil {
		return err
	}
	return s.fs.RemoveApp(app)
}
