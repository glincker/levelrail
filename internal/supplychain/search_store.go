package supplychain

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

var _ SearchStore = (*SQLStore)(nil)

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

func searchKey(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// A rollback deploys a digest ref or a pin tag and has no record of its own, so
// the record of an earlier attempt with the same content describes it. The serving
// attempt is the one desired_services runs; a build a publish lock still holds is not live.
const servingQuery = `
	SELECT s.name, a.id, COALESCE((
		SELECT r.attempt_id FROM deploy_supply_chain r JOIN deploy_attempts b ON b.id = r.attempt_id
		WHERE r.app_name = s.name AND (
			b.id = a.id
			OR (b.image = a.image AND (instr(a.image, '@sha256:') > 0 OR (a.commit_sha != '' AND b.commit_sha = a.commit_sha)))
			OR (b.image_digest != '' AND (b.image_digest = a.image_digest OR instr(a.image, '@' || b.image_digest) > 0))
			OR b.id IN (SELECT q.deploy_attempt_id FROM rollback_pins p
				JOIN rollback_pins q ON q.service_name = p.service_name AND q.image_id = p.image_id
				WHERE p.service_name = s.name AND p.pin_ref = a.image))
		ORDER BY (b.id = a.id) DESC, r.generated_at DESC LIMIT 1), '')
	FROM desired_services s
	JOIN deploy_attempts a ON a.id = (SELECT d.id FROM deploy_attempts d
		WHERE d.service_name = s.name AND d.status = ?
			AND NOT EXISTS (SELECT 1 FROM held_builds h WHERE h.deploy_id = d.id AND h.published_at IS NULL)
		ORDER BY (d.image = s.image) DESC, d.started_at DESC LIMIT 1)
	WHERE s.suspended = 0`

// ServingReleases implements SearchStore.
func (s *SQLStore) ServingReleases(ctx context.Context) ([]ServingRelease, error) {
	// ref: 616403d5ae03
	rows, err := s.db.QueryContext(ctx, servingQuery, store.DeployAttemptStatusSucceeded)
	if err != nil {
		return nil, fmt.Errorf("store: list serving releases: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ServingRelease
	for rows.Next() {
		var r ServingRelease
		if err := rows.Scan(&r.App, &r.AttemptID, &r.RecordID); err != nil {
			return nil, fmt.Errorf("store: scan serving release: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// eachBatch runs query once per chunk of ids; query holds one %s for the id placeholders.
func (s *SQLStore) eachBatch(ctx context.Context, query string, ids []string, tail []any, row func(*sql.Rows) error) error {
	for start := 0; start < len(ids); start += lookupBatch {
		chunk := ids[start:min(start+lookupBatch, len(ids))]
		args := make([]any, 0, len(chunk)+len(tail))
		for _, id := range chunk {
			args = append(args, id)
		}
		args = append(args, tail...)
		if err := s.scanRows(ctx, fmt.Sprintf(query, placeholders(len(chunk))), args, row); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLStore) scanRows(ctx context.Context, query string, args []any, row func(*sql.Rows) error) error {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("store: search supply chain index: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := row(rows); err != nil {
			return fmt.Errorf("store: scan supply chain index: %w", err)
		}
	}
	return rows.Err()
}

// IndexStates implements SearchStore.
func (s *SQLStore) IndexStates(ctx context.Context, attemptIDs []string) (map[string]IndexState, error) {
	out := make(map[string]IndexState, len(attemptIDs))
	err := s.eachBatch(ctx, `SELECT attempt_id, packages, findings, packages_truncated, findings_truncated, findings_scanned_at, failures
		FROM supply_chain_index WHERE attempt_id IN (%s)`, attemptIDs, nil, func(rows *sql.Rows) error {
		var id string
		var st IndexState
		if err := rows.Scan(&id, &st.Packages, &st.Findings, &st.PackagesTruncated, &st.FindingsTruncated, &st.FindingsAt, &st.Failures); err != nil {
			return err
		}
		out[id] = st
		return nil
	})
	return out, err
}

var errIndexSkipped = errors.New("store: supply chain index write skipped")

// replaceIndex runs write in a transaction, only while the record it describes still exists.
// clear must be a write, so the transaction holds the write lock before the check.
func (s *SQLStore) replaceIndex(ctx context.Context, app, attemptID, clearQuery string, write func(*sql.Tx, string) error) error {
	fail := func(err error) error { return fmt.Errorf("store: index supply chain record %q: %w", attemptID, err) }
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, clearQuery, attemptID); err != nil {
		return fail(err)
	}
	var scannedAt string
	err = tx.QueryRowContext(ctx, `SELECT scanned_at FROM deploy_supply_chain WHERE attempt_id = ? AND app_name = ?`, attemptID, app).Scan(&scannedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fail(err)
	}
	if err := write(tx, scannedAt); err != nil {
		if errors.Is(err, errIndexSkipped) {
			return nil
		}
		return fail(err)
	}
	if err := tx.Commit(); err != nil {
		return fail(err)
	}
	return nil
}

// IndexPackages implements SearchStore. It writes nothing once the record is gone.
func (s *SQLStore) IndexPackages(ctx context.Context, app, attemptID string, pkgs []Package, truncated bool) error {
	return s.replaceIndex(ctx, app, attemptID, `DELETE FROM supply_chain_packages WHERE attempt_id = ?`, func(tx *sql.Tx, _ string) error {
		ins, err := tx.PrepareContext(ctx, `INSERT INTO supply_chain_packages (attempt_id, name_key, name, version, type) VALUES (?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer func() { _ = ins.Close() }()
		for _, p := range pkgs {
			if _, err := ins.ExecContext(ctx, attemptID, searchKey(p.Name), p.Name, p.Version, p.Type); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO supply_chain_index (attempt_id, app_name, packages, packages_truncated, indexed_at) VALUES (?, ?, 1, ?, ?)
			ON CONFLICT(attempt_id) DO UPDATE SET packages = 1, packages_truncated = excluded.packages_truncated, failures = 0, indexed_at = excluded.indexed_at`,
			attemptID, app, truncated, fmtTime(time.Now()))
		return err
	})
}

// IndexFindings implements SearchStore. It writes only findings of the scan the record
// holds now, and never replaces a full list of that scan with a partial one.
func (s *SQLStore) IndexFindings(ctx context.Context, app, attemptID string, in FindingsIndex) error {
	scannedAt := fmtTime(in.ScannedAt)
	return s.replaceIndex(ctx, app, attemptID, `UPDATE supply_chain_index SET findings = findings WHERE attempt_id = ?`, func(tx *sql.Tx, current string) error {
		if current != scannedAt {
			return errIndexSkipped
		}
		if in.State == findingsPartial {
			var full int
			err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM supply_chain_index WHERE attempt_id = ? AND findings = ? AND findings_scanned_at = ?`,
				attemptID, findingsFull, scannedAt).Scan(&full)
			if err != nil {
				return err
			}
			if full > 0 {
				return errIndexSkipped
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM supply_chain_findings WHERE attempt_id = ?`, attemptID); err != nil {
			return err
		}
		ins, err := tx.PrepareContext(ctx, `INSERT INTO supply_chain_findings (attempt_id, vuln_key, vuln_id, package_key, package, version, fixed_version, severity) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer func() { _ = ins.Close() }()
		for _, v := range in.Vulns {
			if _, err := ins.ExecContext(ctx, attemptID, searchKey(v.ID), v.ID, searchKey(v.Package), v.Package, v.Version, v.FixedVersion, v.Severity); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO supply_chain_index (attempt_id, app_name, findings, findings_truncated, findings_scanned_at, indexed_at) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(attempt_id) DO UPDATE SET findings = excluded.findings, findings_truncated = excluded.findings_truncated,
				findings_scanned_at = excluded.findings_scanned_at, indexed_at = excluded.indexed_at`,
			attemptID, app, in.State, in.Truncated, scannedAt, fmtTime(time.Now()))
		return err
	})
}

// MarkIndexFailed adds failures to a record's count, so an SBOM that cannot be indexed stops being retried.
func (s *SQLStore) MarkIndexFailed(ctx context.Context, app, attemptID string, failures int) error {
	return s.replaceIndex(ctx, app, attemptID, `UPDATE supply_chain_index SET failures = failures WHERE attempt_id = ?`, func(tx *sql.Tx, _ string) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO supply_chain_index (attempt_id, app_name, failures, indexed_at) VALUES (?, ?, ?, ?)
			ON CONFLICT(attempt_id) DO UPDATE SET failures = failures + excluded.failures`,
			attemptID, app, failures, fmtTime(time.Now()))
		return err
	})
}

func (s *SQLStore) dropIndex(ctx context.Context, attemptID string) error {
	for _, q := range []string{
		`DELETE FROM supply_chain_packages WHERE attempt_id = ?`,
		`DELETE FROM supply_chain_findings WHERE attempt_id = ?`,
		`DELETE FROM supply_chain_index WHERE attempt_id = ?`,
	} {
		if _, err := s.db.ExecContext(ctx, q, attemptID); err != nil {
			return fmt.Errorf("store: drop supply chain index of %q: %w", attemptID, err)
		}
	}
	return nil
}

func (s *SQLStore) dropAppIndex(ctx context.Context, app string) error {
	return s.dropListed(ctx, `SELECT attempt_id FROM supply_chain_index WHERE app_name = ?`, app)
}

func (s *SQLStore) dropListed(ctx context.Context, query string, args ...any) error {
	var ids []string
	if err := s.scanRows(ctx, query, args, func(rows *sql.Rows) error {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
		return nil
	}); err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.dropIndex(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// PruneIndex keeps the newest keep indexed releases of each app in serving, plus the record serving it.
func (s *SQLStore) PruneIndex(ctx context.Context, serving map[string]string, keep int) error {
	for app, record := range serving {
		if err := s.dropListed(ctx, `SELECT attempt_id FROM (SELECT attempt_id FROM supply_chain_index WHERE app_name = ? ORDER BY indexed_at DESC LIMIT -1 OFFSET ?) WHERE attempt_id != ?`,
			app, keep, record); err != nil {
			return err
		}
	}
	return nil
}

// FindPackages implements SearchStore. Names match exactly, ignoring case.
func (s *SQLStore) FindPackages(ctx context.Context, attemptIDs []string, name, version string, limit int) ([]IndexedPackage, error) {
	var out []IndexedPackage
	err := s.eachBatch(ctx, `SELECT DISTINCT attempt_id, name, version, type FROM supply_chain_packages
		WHERE attempt_id IN (%s) AND name_key = ? AND (? = '' OR version = ?) ORDER BY attempt_id, name, version LIMIT ?`,
		attemptIDs, []any{searchKey(name), version, version, limit}, func(rows *sql.Rows) error {
			var p IndexedPackage
			if err := rows.Scan(&p.AttemptID, &p.Name, &p.Version, &p.Type); err != nil {
				return err
			}
			out = append(out, p)
			return nil
		})
	return out, err
}

const findingColumns = `attempt_id, vuln_id, package, version, fixed_version, severity`

func scanFinding(out *[]IndexedFinding) func(*sql.Rows) error {
	return func(rows *sql.Rows) error {
		var f IndexedFinding
		if err := rows.Scan(&f.AttemptID, &f.ID, &f.Package, &f.Version, &f.FixedVersion, &f.Severity); err != nil {
			return err
		}
		*out = append(*out, f)
		return nil
	}
}

// FindAdvisory implements SearchStore.
func (s *SQLStore) FindAdvisory(ctx context.Context, attemptIDs []string, id, version string, limit int) ([]IndexedFinding, error) {
	var out []IndexedFinding
	err := s.eachBatch(ctx, `SELECT `+findingColumns+` FROM supply_chain_findings
		WHERE attempt_id IN (%s) AND vuln_key = ? AND (? = '' OR version = ?) ORDER BY attempt_id, package, version LIMIT ?`,
		attemptIDs, []any{searchKey(id), version, version, limit}, scanFinding(&out))
	return out, err
}

// PackageFindings implements SearchStore.
func (s *SQLStore) PackageFindings(ctx context.Context, attemptID, name string, limit int) ([]IndexedFinding, error) {
	var out []IndexedFinding
	err := s.scanRows(ctx, `SELECT `+findingColumns+` FROM supply_chain_findings WHERE attempt_id = ? AND package_key = ? ORDER BY vuln_id LIMIT ?`,
		[]any{attemptID, searchKey(name), limit}, scanFinding(&out))
	return out, err
}
