package cpbackup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"filippo.io/age"

	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/store"
)

// Schema compatibility and identity key results of a preflight.
const (
	SchemaCompatible = "compatible"
	SchemaNewer      = "newer"
	SchemaUnknown    = "unknown"

	KeyOpens      = "opens"
	KeyWrong      = "wrong_key"
	KeyUnreadable = "unreadable"
	KeyNotChecked = "not_checked"
)

const (
	maxAgeHeader    = 64 << 10
	maxIdentityText = 8 << 10
	maxFieldLen     = 80
)

// ErrBadIdentity carries no parser detail, which could quote key material.
var ErrBadIdentity = errors.New("the identity key could not be parsed: paste the AGE-SECRET-KEY line or the whole identity file")

// safeKey limits listed keys to characters that are harmless inside a quoted shell command.
var safeKey = regexp.MustCompile(`^[A-Za-z0-9._/:=+@-]+$`)

// ReadOnlyBucket is all a preflight may do to a bucket; it has no way to write.
type ReadOnlyBucket interface {
	Get(ctx context.Context, key string) (io.ReadCloser, int64, error)
	List(ctx context.Context, prefix, token string, limit int32) (objectstore.ListPage, error)
}

// ParseIdentityText parses identity keys held in memory.
func ParseIdentityText(text string) ([]age.Identity, error) {
	// ref: 07cb62339474
	if len(text) > maxIdentityText {
		return nil, ErrBadIdentity
	}
	ids, err := age.ParseIdentities(strings.NewReader(strings.TrimSpace(text) + "\n"))
	if err != nil || len(ids) == 0 {
		return nil, ErrBadIdentity
	}
	return ids, nil
}

// PreflightOptions bound one preflight.
type PreflightOptions struct {
	Prefix       string
	Identities   []age.Identity
	MaxObjects   int
	MaxSnapshots int
	Now          time.Time
}

// PreflightSnapshot is one restorable backup as listed.
type PreflightSnapshot struct {
	Key           string    `json:"key"`
	InstallID     string    `json:"install_id"`
	CreatedAt     time.Time `json:"created_at"`
	AgeSeconds    int64     `json:"age_seconds"`
	SizeBytes     int64     `json:"size_bytes"`
	Schema        string    `json:"schema"`
	SchemaVersion int       `json:"schema_version,omitempty"`
	BinaryVersion string    `json:"binary_version,omitempty"`
	// Certs reports whether the backup holds the certificate store and ACME account; nil when the manifest predates them.
	Certs *CertInfo `json:"certs,omitempty"`
}

// PreflightResult is what a preflight found.
type PreflightResult struct {
	// Total counts complete backups seen; Snapshots holds only the newest of them.
	Total           int                 `json:"total"`
	Snapshots       []PreflightSnapshot `json:"snapshots"`
	SupportedSchema int                 `json:"supported_schema"`
	// KeyCheck is about the first entry of Snapshots and covers its age header only.
	KeyCheck string `json:"key_check"`
	// Truncated means the listing hit its bound, so newer backups may be missing.
	Truncated bool `json:"truncated"`
}

type boundedList struct {
	ro        ReadOnlyBucket
	left      int
	truncated bool
}

func (b *boundedList) List(ctx context.Context, prefix, token string, limit int32) (objectstore.ListPage, error) {
	page, err := b.ro.List(ctx, prefix, token, limit)
	if err != nil {
		return page, err
	}
	b.left -= max(len(page.Objects), 1)
	if b.left <= 0 && page.Next != "" {
		b.truncated, page.Next = true, ""
	}
	return page, nil
}

// Preflight lists restorable backups and tries the identity against the newest. It only reads.
func Preflight(ctx context.Context, b ReadOnlyBucket, opts PreflightOptions) (PreflightResult, error) {
	res := PreflightResult{Snapshots: []PreflightSnapshot{}, KeyCheck: KeyNotChecked}
	latest, err := store.MaxSchemaVersion()
	if err != nil {
		return res, fmt.Errorf("read supported schema: %w", err)
	}
	res.SupportedSchema = latest
	prefix := strings.TrimPrefix(opts.Prefix, "/")
	if prefix == "" {
		prefix = Prefix + "/"
	}
	bounded := &boundedList{ro: b, left: opts.MaxObjects}
	remotes, err := listRemotes(ctx, bounded, prefix)
	if err != nil {
		return res, err
	}
	res.Truncated = bounded.truncated
	for _, r := range remotes {
		if !r.Complete || !safeKey.MatchString(r.Key) {
			continue
		}
		res.Total++
		if len(res.Snapshots) >= opts.MaxSnapshots {
			continue
		}
		install, _, err := ParseKey(r.Key)
		if err != nil {
			continue
		}
		s := PreflightSnapshot{Key: r.Key, InstallID: install, CreatedAt: r.CreatedAt, AgeSeconds: int64(opts.Now.Sub(r.CreatedAt).Seconds()), SizeBytes: r.SizeBytes, Schema: SchemaUnknown}
		if m, err := readOnlyManifest(ctx, b, r.Key); err == nil {
			s.SchemaVersion, s.BinaryVersion, s.Certs = m.SchemaVersion, clip(m.BinaryVersion), m.Certs
			if m.SchemaVersion > latest {
				s.Schema = SchemaNewer
			} else if m.SchemaVersion > 0 {
				s.Schema = SchemaCompatible
			}
		}
		res.Snapshots = append(res.Snapshots, s)
	}
	if len(res.Snapshots) > 0 {
		res.KeyCheck = checkHeader(ctx, b, res.Snapshots[0].Key, opts.Identities)
	}
	return res, ctx.Err()
}

func clip(s string) string {
	if len(s) > maxFieldLen {
		return s[:maxFieldLen]
	}
	return s
}

func readOnlyManifest(ctx context.Context, b ReadOnlyBucket, dataKey string) (Manifest, error) {
	rc, _, err := b.Get(ctx, ManifestKey(dataKey))
	if err != nil {
		return Manifest{}, fmt.Errorf("download manifest: %w", err)
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(rc, maxManifestSize))
	if err != nil {
		return Manifest{}, fmt.Errorf("read manifest: %w", err)
	}
	return ParseManifest(data)
}

// checkHeader unwraps the file key from the age header and reads no payload.
func checkHeader(ctx context.Context, b ReadOnlyBucket, key string, ids []age.Identity) string {
	rc, _, err := b.Get(ctx, key)
	if err != nil {
		return KeyUnreadable
	}
	defer func() { _ = rc.Close() }()
	_, err = age.Decrypt(io.LimitReader(rc, maxAgeHeader), ids...)
	var noMatch *age.NoIdentityMatchError
	switch {
	case err == nil:
		return KeyOpens
	case errors.As(err, &noMatch):
		return KeyWrong
	}
	return KeyUnreadable
}
