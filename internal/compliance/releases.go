package compliance

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// releaseScanLimit is the most releases the store returns in one listing, across all apps.
const releaseScanLimit = 2000

// Part names reported in releaseRecord.Missing.
const (
	partSBOM       = "sbom"
	partScan       = "vulnerability_scan"
	partProvenance = "provenance"
	partApprover   = "approver"
)

const releaseNote = "One entry per successful release in the range. A part listed under missing has no record here. " +
	"VEX statements reflect the accepted findings at the time this file was generated, not at release time."

// ChainRecord is what the supply chain kept for one deploy attempt.
type ChainRecord struct {
	SBOMFormat    string
	SBOMPackages  int
	SBOMBytes     int64
	Scanner       string
	ScannedAt     time.Time
	Scan          any // nil when never scanned
	HasProvenance bool
}

// ReleaseChain is injected so this package does not link the scanners and builders.
type ReleaseChain interface {
	ReleaseRecords(ctx context.Context, attemptIDs []string) (map[string]ChainRecord, error)
	// ReleaseVEX is nil when the app has no live accepted finding.
	ReleaseVEX(ctx context.Context, app string, now time.Time) (any, error)
}

// SetReleaseChain sets where the releases section reads SBOMs, scans and VEX from.
func (s *Service) SetReleaseChain(c ReleaseChain) { s.chain = c }

type releaseSBOM struct {
	Format   string `json:"format"`
	Packages int    `json:"packages"`
	Bytes    int64  `json:"bytes"`
}

type releaseScan struct {
	Scanner   string    `json:"scanner"`
	ScannedAt time.Time `json:"scanned_at"`
	Result    any       `json:"result"`
}

type releaseProvenance struct {
	ImageDigest string     `json:"image_digest,omitempty"`
	RecordedAt  *time.Time `json:"recorded_at,omitempty"`
}

type releaseApprover struct {
	ApprovalID string `json:"approval_id"`
	ApprovedBy string `json:"approved_by"`
	ApprovedAt string `json:"approved_at"`
}

type releaseRecord struct {
	ID         string             `json:"id"`
	App        string             `json:"app"`
	Image      string             `json:"image"`
	Commit     string             `json:"commit,omitempty"`
	ReleasedAt time.Time          `json:"released_at"`
	SBOM       *releaseSBOM       `json:"sbom,omitempty"`
	Scan       *releaseScan       `json:"vulnerability_scan,omitempty"`
	VEX        any                `json:"vex,omitempty"`
	Provenance *releaseProvenance `json:"provenance,omitempty"`
	Approver   *releaseApprover   `json:"approver,omitempty"`
	Missing    []string           `json:"missing"`
}

type releaseFile struct {
	Note      string          `json:"note"`
	Truncated bool            `json:"truncated,omitempty"`
	Releases  []releaseRecord `json:"releases"`
}

func (s *Service) writeReleases(ctx context.Context, w io.Writer, from, to time.Time) error {
	// ref: 64d667a53b6f
	rows, err := s.db.ListRecentSucceededDeployAttempts(ctx, releaseScanLimit)
	if err != nil {
		return fmt.Errorf("list releases: %w", err)
	}
	approvals, err := s.db.ListDeployApprovals(ctx, store.DeployApprovalStatusApproved, "")
	if err != nil {
		return fmt.Errorf("list deploy approvals: %w", err)
	}
	var in []store.DeployAttempt
	var ids []string
	for _, a := range rows {
		if a.FinishedAt != nil && !a.FinishedAt.Before(from) && a.FinishedAt.Before(to) {
			in = append(in, a)
			ids = append(ids, a.ID)
		}
	}
	attempts, err := s.approvalCandidates(ctx, in, approvals)
	if err != nil {
		return err
	}
	approved := matchApprovers(attempts, approvals)
	records := map[string]ChainRecord{}
	if s.chain != nil {
		if records, err = s.chain.ReleaseRecords(ctx, ids); err != nil {
			return fmt.Errorf("list supply chain records: %w", err)
		}
	}

	out := releaseFile{Note: releaseNote, Releases: []releaseRecord{},
		Truncated: len(rows) == releaseScanLimit && !rows[len(rows)-1].StartedAt.Before(from)}
	vex := map[string]any{}
	for _, a := range in {
		doc, seen := vex[a.ServiceName]
		if !seen && s.chain != nil {
			if doc, err = s.chain.ReleaseVEX(ctx, a.ServiceName, s.now()); err != nil {
				return err
			}
			vex[a.ServiceName] = doc
		}
		r := releaseRecord{ID: a.ID, App: a.ServiceName, Image: a.Image, Commit: a.CommitSHA, ReleasedAt: *a.FinishedAt,
			VEX: doc, Approver: approved[a.ID], Missing: []string{}}
		rec := records[a.ID]
		if rec.SBOMBytes > 0 {
			r.SBOM = &releaseSBOM{Format: rec.SBOMFormat, Packages: rec.SBOMPackages, Bytes: rec.SBOMBytes}
		}
		if rec.Scan != nil {
			r.Scan = &releaseScan{Scanner: rec.Scanner, ScannedAt: rec.ScannedAt, Result: rec.Scan}
		}
		att, err := s.db.GetBuildAttestation(ctx, a.ID)
		switch {
		case err == nil:
			r.Provenance = &releaseProvenance{ImageDigest: att.ImageDigest, RecordedAt: &att.CreatedAt}
		case !errors.Is(err, store.ErrBuildAttestationNotFound):
			return fmt.Errorf("get build attestation: %w", err)
		case rec.HasProvenance:
			r.Provenance = &releaseProvenance{}
		}
		for _, part := range []struct {
			name   string
			absent bool
		}{
			{partSBOM, r.SBOM == nil},
			{partScan, r.Scan == nil},
			{partProvenance, r.Provenance == nil},
			{partApprover, r.Approver == nil},
		} {
			if part.absent {
				r.Missing = append(r.Missing, part.name)
			}
		}
		out.Releases = append(out.Releases, r)
	}
	return writeJSON(w, out)
}

// approvalCandidates lists every attempt, whatever its outcome, of each released
// app that has an approval naming no attempt.
func (s *Service) approvalCandidates(ctx context.Context, released []store.DeployAttempt, approvals []store.DeployApproval) ([]store.DeployAttempt, error) {
	unnamed := map[string]bool{}
	for _, ap := range approvals {
		if ap.HeldAttemptID == "" {
			unnamed[ap.ServiceName] = true
		}
	}
	var out []store.DeployAttempt
	for _, a := range released {
		if !unnamed[a.ServiceName] {
			continue
		}
		delete(unnamed, a.ServiceName)
		list, err := s.db.ListDeployAttempts(ctx, a.ServiceName)
		if err != nil {
			return nil, fmt.Errorf("list attempts for approvals: %w", err)
		}
		out = append(out, list...)
	}
	return out, nil
}

// matchApprovers maps attempt IDs to who approved them. An attempt no approval
// names, or could be claimed by two, gets no approver rather than a guess.
func matchApprovers(attempts []store.DeployAttempt, approvals []store.DeployApproval) map[string]*releaseApprover {
	out := map[string]*releaseApprover{}
	inferred := map[string][]*releaseApprover{}
	for _, ap := range approvals {
		switch ap.Action {
		case store.DeployApprovalActionDeploy, store.DeployApprovalActionPromote, store.DeployApprovalActionReplay:
		default:
			continue
		}
		who := &releaseApprover{ApprovalID: ap.ID, ApprovedBy: ap.ApprovedByName, ApprovedAt: ap.DecidedAt}
		if ap.HeldAttemptID != "" {
			out[ap.HeldAttemptID] = who
			continue
		}
		if id := releasedAttempt(attempts, ap); id != "" {
			inferred[id] = append(inferred[id], who)
		}
	}
	for id, who := range inferred {
		if out[id] == nil && len(who) == 1 {
			out[id] = who[0]
		}
	}
	return out
}

// releasedAttempt is the only attempt of the approval's app and image started
// while it was open. DecidedAt is written after the change applies, so a later
// start is a different deploy.
func releasedAttempt(attempts []store.DeployAttempt, ap store.DeployApproval) string {
	created, err := time.Parse(time.RFC3339Nano, ap.CreatedAt)
	if err != nil {
		return ""
	}
	decided, err := time.Parse(time.RFC3339Nano, ap.DecidedAt)
	if err != nil {
		return ""
	}
	id := ""
	for _, a := range attempts {
		if a.ServiceName != ap.ServiceName || a.Image != ap.Image || a.StartedAt.Before(created) || a.StartedAt.After(decided) {
			continue
		}
		if id != "" {
			return ""
		}
		id = a.ID
	}
	return id
}
