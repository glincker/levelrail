package cpbackup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Prefix is the top-level key prefix for off-box control plane backups.
const Prefix = "cp-backups"

const (
	dataSuffix     = ".db.age"
	manifestSuffix = ".json"
	manifestFormat = 1
	// manifestBundleFormat marks bundled backups so older binaries refuse them instead of misreading a tar.
	manifestBundleFormat = 2
)

// Manifest describes one off-box backup. It is stored unencrypted beside the
// ciphertext and holds no key material.
type Manifest struct {
	ManifestVersion int    `json:"manifest_version"`
	InstallID       string `json:"install_id"`
	// InstanceID is the control plane Instance ID at backup time; older manifests omit it.
	InstanceID    string    `json:"instance_id,omitempty"`
	Key           string    `json:"key"`
	CreatedAt     time.Time `json:"created_at"`
	BinaryVersion string    `json:"binary_version"`
	SchemaVersion int       `json:"schema_version"`
	// MigrationsApplied is the row count of the snapshot's schema_migrations.
	MigrationsApplied int    `json:"migrations_applied"`
	SHA256            string `json:"sha256"`
	SizeBytes         int64  `json:"size_bytes"`
	PlainSHA256       string `json:"plain_sha256"`
	PlainSizeBytes    int64  `json:"plain_size_bytes"`
	Compression       string `json:"compression"`
	Encryption        string `json:"encryption"`
	RecipientCount    int    `json:"recipient_count"`
	// ContainsWrappedSecrets is true: the database holds secret ciphertexts and
	// wrapped data keys. IncludesMasterKey is always false.
	ContainsWrappedSecrets bool `json:"contains_wrapped_secrets"`
	IncludesMasterKey      bool `json:"includes_master_key"`
	// MasterKeyFP is the fingerprint of the master key that wraps the snapshot's data keys; older manifests omit it.
	MasterKeyFP string `json:"master_key_fp,omitempty"`
	// MAC authenticates the manifest under the master key; older manifests omit it.
	MAC string `json:"mac,omitempty"`
	// Bundle is "tar" when the payload holds levelrail.db and alerting.db; empty means a bare database.
	Bundle           string `json:"bundle,omitempty"`
	IncludesAlerting bool   `json:"includes_alerting,omitempty"`
	// AlertingWarning says why alerting.db was left out although it exists.
	AlertingWarning string `json:"alerting_warning,omitempty"`
	// Certs describes the certificate store and ACME account the database snapshot carries; nil on older backups.
	Certs *CertInfo `json:"certs,omitempty"`
}

var keyPattern = regexp.MustCompile(`^` + Prefix + `/([^/]+)/(\d{4})/(\d{2})/(\d{2})/(\d{8}T\d{6}Z)\.db\.age$`)

// DataKey is the ciphertext object key for a backup taken at ts.
func DataKey(installID string, ts time.Time) string {
	ts = ts.UTC()
	return fmt.Sprintf("%s/%s/%s/%s%s", Prefix, installID, ts.Format("2006/01/02"), ts.Format(nameLayout), dataSuffix)
}

// ManifestKey is the manifest object key beside a ciphertext key.
func ManifestKey(dataKey string) string {
	return strings.TrimSuffix(dataKey, dataSuffix) + manifestSuffix
}

// ParseKey extracts the install id and timestamp from a ciphertext key.
func ParseKey(key string) (installID string, ts time.Time, err error) {
	m := keyPattern.FindStringSubmatch(key)
	if m == nil {
		return "", time.Time{}, fmt.Errorf("not a control plane backup key: %q", key)
	}
	ts, err = time.Parse(nameLayout, m[5])
	if err != nil {
		return "", time.Time{}, fmt.Errorf("parse backup key time: %w", err)
	}
	return m[1], ts.UTC(), nil
}

func formatFor(bundle string) int {
	if bundle != "" {
		return manifestBundleFormat
	}
	return manifestFormat
}

// ErrBadManifest means a manifest is unreadable or self-inconsistent.
var ErrBadManifest = errors.New("invalid backup manifest")

// ParseManifest decodes and sanity-checks a manifest.
func ParseManifest(data []byte) (Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("%w: %w", ErrBadManifest, err)
	}
	switch {
	case m.ManifestVersion != manifestFormat && m.ManifestVersion != manifestBundleFormat:
		return Manifest{}, fmt.Errorf("%w: unsupported manifest version %d", ErrBadManifest, m.ManifestVersion)
	case m.SHA256 == "" || m.PlainSHA256 == "" || m.SizeBytes <= 0 || m.PlainSizeBytes <= 0:
		return Manifest{}, fmt.Errorf("%w: missing checksum or size", ErrBadManifest)
	case m.InstallID == "" || m.Key == "":
		return Manifest{}, fmt.Errorf("%w: missing install id or key", ErrBadManifest)
	}
	return m, nil
}

func inspectMigrationCount(ctx context.Context, path string) (int, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return 0, fmt.Errorf("open snapshot: %w", err)
	}
	defer func() { _ = db.Close() }()
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count applied migrations: %w", err)
	}
	return n, nil
}
