package addons

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/plugin"
)

// indexFormat differs from the plugin catalog tag, so an envelope signed for
// one catalog never verifies as the other.
const (
	indexFormat   = "addon-index-v1"
	indexVersion  = 1
	maxIndexBytes = 1 << 20
	maxAddons     = 2000
	maxKeys       = 200
	maxRevoked    = 2000
	maxMirrors    = 6
)

// ErrRevoked means the index revokes the add-on version or its manifest hash.
var ErrRevoked = errors.New("addons: the add-on is revoked by the index")

// ErrUntrustedKey means the publisher key is not vouched for by the index root.
var ErrUntrustedKey = errors.New("addons: the publisher key is not trusted")

// ErrNotListed means the entry is not exactly what the signed index lists.
var ErrNotListed = errors.New("addons: the entry is not listed in the index")

// ErrIndexStale means the index is older than the allowed age.
var ErrIndexStale = errors.New("addons: the index is too old")

// IndexEntry is one listed add-on version. Everything in it is covered by the index signature.
type IndexEntry struct {
	ID             string   `json:"id"`
	Kind           string   `json:"kind"`
	Version        string   `json:"version"`
	Publisher      string   `json:"publisher"`
	PublisherKeyID string   `json:"publisher_key_id"`
	Summary        string   `json:"summary"`
	MinLevelrail   string   `json:"min_levelrail"`
	ManifestSHA256 string   `json:"manifest_sha256"`
	ManifestSig    string   `json:"manifest_signature"`
	PackSHA256     string   `json:"pack_sha256"`
	PackSize       int64    `json:"pack_size"`
	URLs           []string `json:"urls"`
}

// Revocation names one add-on version or one manifest hash to disable.
type Revocation struct {
	ID             string `json:"id"`
	Version        string `json:"version"`
	ManifestSHA256 string `json:"manifest_sha256"`
	Reason         string `json:"reason"`
}

// Index is the signed catalog payload. Sequence only ever grows.
type Index struct {
	Version       int               `json:"version"`
	GeneratedAt   string            `json:"generated_at"`
	Sequence      int64             `json:"sequence"`
	PublisherKeys []plugin.IndexKey `json:"publisher_keys"`
	Addons        []IndexEntry      `json:"addons"`
	Revoked       []Revocation      `json:"revoked"`
}

// SignIndex validates idx and returns the signed envelope bytes.
func SignIndex(priv ed25519.PrivateKey, idx Index) ([]byte, error) {
	if err := idx.validate(); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(idx)
	if err != nil {
		return nil, fmt.Errorf("addons: encode index: %w", err)
	}
	return plugin.SignEnvelope(priv, indexFormat, payload)
}

// IndexState is what the caller last accepted, persisted between fetches.
type IndexState struct {
	Sequence   int64
	PayloadSHA string
}

// ParseIndex verifies the envelope against root, then enforces freshness: the
// sequence must not go back, an equal sequence must carry the same payload, and
// generated_at must be within lim.IndexMaxAge (zero disables the age check).
// It returns the index plus the sha256 of the signed payload.
func ParseIndex(raw []byte, root ed25519.PublicKey, last IndexState, lim Limits, now time.Time) (Index, string, error) {
	payload, err := plugin.OpenEnvelope(raw, root, indexFormat, maxIndexBytes)
	if err != nil {
		return Index{}, "", err
	}
	var idx Index
	dec := json.NewDecoder(bytes.NewReader(payload))
	if err := dec.Decode(&idx); err != nil {
		return Index{}, "", plugin.ErrIndexFormat
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Index{}, "", plugin.ErrIndexFormat
	}
	if err := idx.validate(); err != nil {
		return Index{}, "", fmt.Errorf("%w: %w", plugin.ErrIndexFormat, err)
	}
	sum := sha256.Sum256(payload)
	sha := hex.EncodeToString(sum[:])
	if idx.Sequence < last.Sequence || (idx.Sequence == last.Sequence && last.PayloadSHA != "" && sha != last.PayloadSHA) {
		return Index{}, "", plugin.ErrIndexReplay
	}
	if lim.IndexMaxAge > 0 {
		gen, _ := time.Parse(time.RFC3339, idx.GeneratedAt)
		if now.Sub(gen) > lim.IndexMaxAge {
			return Index{}, "", ErrIndexStale
		}
	}
	return idx, sha, nil
}

func (idx *Index) validate() error {
	if idx.Version != indexVersion {
		return fmt.Errorf("index version must be %d", indexVersion)
	}
	if _, err := time.Parse(time.RFC3339, idx.GeneratedAt); err != nil {
		return errors.New("generated_at must be an RFC 3339 time")
	}
	if idx.Sequence < 1 {
		return errors.New("sequence must be a positive integer")
	}
	if len(idx.Addons) > maxAddons || len(idx.PublisherKeys) > maxKeys || len(idx.Revoked) > maxRevoked {
		return errors.New("index lists too many add-ons, keys or revocations")
	}
	keys := map[string]string{}
	for i, k := range idx.PublisherKeys {
		pub, err := plugin.ParsePublicKey(k.PublicKey)
		if err != nil || plugin.Fingerprint(pub) != k.KeyID {
			return fmt.Errorf("publisher key %d: key_id is not the fingerprint of public_key", i)
		}
		keys[k.KeyID] = k.Name
	}
	seen := map[string]bool{}
	owner := map[string]string{}
	for i := range idx.Addons {
		e := &idx.Addons[i]
		if err := e.validate(keys); err != nil {
			return fmt.Errorf("add-on %q: %w", e.ID, err)
		}
		k := e.ID + "@" + e.Version
		if seen[k] {
			return fmt.Errorf("add-on %q is listed twice", k)
		}
		seen[k] = true
		// One id belongs to one publisher and one key across all its versions.
		if o, ok := owner[e.ID]; ok && o != e.Publisher+"|"+e.PublisherKeyID {
			return fmt.Errorf("add-on %q changes publisher or key between versions", e.ID)
		}
		owner[e.ID] = e.Publisher + "|" + e.PublisherKeyID
	}
	for i, r := range idx.Revoked {
		if !idPattern.MatchString(r.ID) || len(r.Reason) > 300 {
			return fmt.Errorf("revocation %d is malformed", i)
		}
		if r.Version == "" && r.ManifestSHA256 == "" {
			return fmt.Errorf("revocation %d names neither a version nor a hash", i)
		}
		if r.Version != "" && !versionPattern.MatchString(r.Version) {
			return fmt.Errorf("revocation %d has a malformed version", i)
		}
		if r.ManifestSHA256 != "" && !sha256Pattern.MatchString(r.ManifestSHA256) {
			return fmt.Errorf("revocation %d has a malformed hash", i)
		}
	}
	if idx.PublisherKeys == nil {
		idx.PublisherKeys = []plugin.IndexKey{}
	}
	if idx.Addons == nil {
		idx.Addons = []IndexEntry{}
	}
	if idx.Revoked == nil {
		idx.Revoked = []Revocation{}
	}
	return nil
}

// validate requires the signing key's name to be the publisher id, which binds a key to the ids it may sign.
func (e *IndexEntry) validate(keys map[string]string) error {
	if _, ok := kindExt[e.Kind]; !ok {
		return fmt.Errorf("%w: %q", ErrUnknownKind, e.Kind)
	}
	if !idPattern.MatchString(e.ID) || !idPattern.MatchString(e.Publisher) || !versionPattern.MatchString(e.Version) {
		return errors.New("id, publisher or version is malformed")
	}
	if len(e.Summary) > 300 {
		return errors.New("summary is too long")
	}
	name, ok := keys[e.PublisherKeyID]
	if !ok {
		return ErrUntrustedKey
	}
	if name != e.Publisher {
		return fmt.Errorf("%w: key is not bound to publisher %q", ErrUntrustedKey, e.Publisher)
	}
	if !sha256Pattern.MatchString(e.ManifestSHA256) || !sha256Pattern.MatchString(e.PackSHA256) {
		return errors.New("manifest_sha256 and pack_sha256 must be lowercase sha256 hex")
	}
	if e.PackSize < 1 || e.PackSize > hardMaxPackBytes {
		return fmt.Errorf("%w: pack_size", ErrTooLarge)
	}
	if len(e.URLs) > maxMirrors {
		return errors.New("too many mirror urls")
	}
	for _, raw := range e.URLs {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(raw) > 500 {
			return errors.New("every url must be a plain https url")
		}
	}
	return nil
}

func (e IndexEntry) equal(o IndexEntry) bool {
	a, b := e, o
	au, bu := a.URLs, b.URLs
	return a.ID == b.ID && a.Kind == b.Kind && a.Version == b.Version && a.Publisher == b.Publisher &&
		a.PublisherKeyID == b.PublisherKeyID && a.Summary == b.Summary && a.MinLevelrail == b.MinLevelrail &&
		a.ManifestSHA256 == b.ManifestSHA256 && a.ManifestSig == b.ManifestSig && a.PackSHA256 == b.PackSHA256 &&
		a.PackSize == b.PackSize && slices.Equal(au, bu)
}

// Find returns the listed entry for an id and version.
func (idx Index) Find(id, version string) (IndexEntry, bool) {
	for _, e := range idx.Addons {
		if e.ID == id && e.Version == version {
			return e, true
		}
	}
	return IndexEntry{}, false
}

// IsRevoked reports whether the index disables this version or manifest hash.
func (idx Index) IsRevoked(id, version, manifestSHA string) (Revocation, bool) {
	for _, r := range idx.Revoked {
		if r.ID != id {
			continue
		}
		if (r.Version != "" && r.Version == version) || (r.ManifestSHA256 != "" && r.ManifestSHA256 == manifestSHA) {
			return r, true
		}
	}
	return Revocation{}, false
}

// Verified is proof that a manifest passed signature, revocation and identity
// checks. Only the Verify functions build it, and Store.Install requires it.
type Verified struct {
	id, kind, version, manifestSHA string
}

// Verify checks manifestRaw against an index entry: hash, revocation, a
// publisher key the index vouches for, and the detached signature. Fails closed.
func (idx Index) Verify(e IndexEntry, manifestRaw []byte) (Verified, error) {
	listed, ok := idx.Find(e.ID, e.Version)
	if !ok || !listed.equal(e) {
		return Verified{}, ErrNotListed
	}
	keys := map[string]string{}
	for _, k := range idx.PublisherKeys {
		keys[k.KeyID] = k.Name
	}
	if err := e.validate(keys); err != nil {
		return Verified{}, err
	}
	got := sha256.Sum256(manifestRaw)
	sha := hex.EncodeToString(got[:])
	if sha != e.ManifestSHA256 {
		return Verified{}, fmt.Errorf("%w: manifest", ErrHash)
	}
	if r, ok := idx.IsRevoked(e.ID, e.Version, sha); ok {
		return Verified{}, fmt.Errorf("%w: %s", ErrRevoked, r.Reason)
	}
	var key *plugin.IndexKey
	for i := range idx.PublisherKeys {
		if idx.PublisherKeys[i].KeyID == e.PublisherKeyID {
			key = &idx.PublisherKeys[i]
		}
	}
	if key == nil {
		return Verified{}, ErrUntrustedKey
	}
	pub, err := plugin.ParsePublicKey(key.PublicKey)
	if err != nil {
		return Verified{}, ErrUntrustedKey
	}
	if err := verifyManifestSig(pub, manifestRaw, e.ManifestSig); err != nil {
		return Verified{}, err
	}
	return identity(e, sha, manifestRaw)
}

// VerifyOffline checks a pack's detached signature against an operator trust
// list, for installs from a local file with no index. cached is the last
// verified index (nil when none was ever fetched) and its revocations apply.
func VerifyOffline(keys []plugin.TrustedKey, keyID string, manifestRaw []byte, sigB64 string, cached *Index) (Verified, error) {
	var pub ed25519.PublicKey
	for _, k := range keys {
		if k.KeyID == keyID && keyID != "" {
			p, err := plugin.ParsePublicKey(k.PublicKey)
			if err != nil {
				return Verified{}, ErrUntrustedKey
			}
			pub = p
		}
	}
	if pub == nil {
		return Verified{}, ErrUntrustedKey
	}
	if err := verifyManifestSig(pub, manifestRaw, sigB64); err != nil {
		return Verified{}, err
	}
	m, err := ParseManifest(manifestRaw, DefaultLimits())
	if err != nil {
		return Verified{}, err
	}
	sum := sha256.Sum256(manifestRaw)
	sha := hex.EncodeToString(sum[:])
	if cached != nil {
		if r, ok := cached.IsRevoked(m.ID, m.Version, sha); ok {
			return Verified{}, fmt.Errorf("%w: %s", ErrRevoked, r.Reason)
		}
	}
	return Verified{id: m.ID, kind: m.Kind, version: m.Version, manifestSHA: sha}, nil
}

func identity(e IndexEntry, sha string, manifestRaw []byte) (Verified, error) {
	m, err := ParseManifest(manifestRaw, DefaultLimits())
	if err != nil {
		return Verified{}, err
	}
	if m.ID != e.ID || m.Kind != e.Kind || m.Version != e.Version || m.Publisher != e.Publisher {
		return Verified{}, bad("manifest identity does not match the index entry")
	}
	return Verified{id: e.ID, kind: e.Kind, version: e.Version, manifestSHA: sha}, nil
}

// TrustRoot parses a base64 root key and accepts it only when it is one of the
// pinned roots, or when this is an addons_dev build.
func TrustRoot(b64 string, pinned []ed25519.PublicKey) (ed25519.PublicKey, error) {
	pub, err := plugin.ParsePublicKey(strings.TrimSpace(b64))
	if err != nil {
		return nil, fmt.Errorf("addons: %w", err)
	}
	for _, p := range pinned {
		if p.Equal(pub) {
			return pub, nil
		}
	}
	if devKeysAllowed {
		return pub, nil
	}
	return nil, ErrUntrustedKey
}
