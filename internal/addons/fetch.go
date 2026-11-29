package addons

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/plugin"
)

// ErrFetch means a download failed before anything could be verified.
var ErrFetch = errors.New("addons: the download failed")

// ErrInsecureURL means the index address is not a plain https URL.
var ErrInsecureURL = errors.New("addons: the index url must be https")

// ErrNoIndex means no verified index is cached yet.
var ErrNoIndex = errors.New("addons: no index has been fetched yet")

const (
	indexCacheFile = "index.json"
	indexStateFile = "state.json"
	maxPackFiles   = 4096
)

// Client fetches the signed index and packs. The default fetchers are the
// plugin marketplace's SSRF-guarded ones, so redirects, timeouts and size caps match.
type Client struct {
	dir        string
	FetchIndex plugin.IndexFetchFunc
	FetchFile  plugin.FetchFunc
	Now        func() time.Time
	mu         sync.Mutex
}

// NewClient keeps the last good index under dataDir/addons-index.
func NewClient(dataDir string) *Client {
	return &Client{dir: filepath.Join(dataDir, "addons-index"), FetchIndex: plugin.FetchIndex, FetchFile: plugin.Fetch, Now: time.Now}
}

type cachedState struct {
	Sequence   int64  `json:"sequence"`
	PayloadSHA string `json:"payload_sha256"`
	ETag       string `json:"etag"`
}

func (c *Client) readCache() ([]byte, cachedState, error) {
	var st cachedState
	raw, err := os.ReadFile(filepath.Join(c.dir, indexCacheFile)) //nolint:gosec // fixed name under the data dir
	if err != nil {
		return nil, st, ErrNoIndex
	}
	sb, err := os.ReadFile(filepath.Join(c.dir, indexStateFile)) //nolint:gosec // fixed name under the data dir
	if err != nil || json.Unmarshal(sb, &st) != nil {
		return nil, cachedState{}, ErrNoIndex
	}
	return raw, st, nil
}

func (c *Client) writeCache(raw []byte, st cachedState) error {
	if err := os.MkdirAll(c.dir, dirMode); err != nil {
		return storeErr("create index cache", err)
	}
	sb, _ := json.Marshal(st)
	// State goes last: a crash between the two leaves the older state, which only re-allows the same or newer sequence.
	for _, f := range []struct {
		name string
		data []byte
	}{{indexCacheFile, raw}, {indexStateFile, sb}} {
		tmp := filepath.Join(c.dir, f.name+".tmp")
		if err := writeFileSync(tmp, f.data); err != nil {
			return storeErr("write index cache", err)
		}
		if err := os.Rename(tmp, filepath.Join(c.dir, f.name)); err != nil {
			return storeErr("write index cache", err)
		}
	}
	return nil
}

// parseWithRoots accepts the index when any root verifies it. A signature miss
// moves on to the next root; replay, stale and format errors stop at once.
func (c *Client) parseWithRoots(raw []byte, roots []ed25519.PublicKey, last IndexState, lim Limits) (Index, string, error) {
	if len(roots) == 0 {
		return Index{}, "", fmt.Errorf("%w: no trust root is pinned or configured", ErrUntrustedKey)
	}
	var sigErr error
	for _, root := range roots {
		idx, sha, err := ParseIndex(raw, root, last, lim, c.Now())
		if err == nil {
			return idx, sha, nil
		}
		if !errors.Is(err, plugin.ErrIndexSignature) {
			return Index{}, "", err
		}
		sigErr = err
	}
	return Index{}, "", fmt.Errorf("%w: %w", ErrUntrustedKey, sigErr)
}

// Refresh fetches the index over https, verifies it against roots, enforces
// sequence and age, then caches it. A failed fetch never replaces the last good index.
func (c *Client) Refresh(ctx context.Context, indexURL string, roots []ed25519.PublicKey, lim Limits) (Index, error) {
	u, err := url.Parse(strings.TrimSpace(indexURL))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return Index{}, ErrInsecureURL
	}
	if len(roots) == 0 {
		return Index{}, fmt.Errorf("%w: no trust root is pinned or configured", ErrUntrustedKey)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cachedRaw, last, cerr := c.readCache()
	etag := ""
	if cerr == nil {
		etag = last.ETag
	}
	res, err := c.FetchIndex(ctx, u.String(), maxIndexBytes, etag)
	if err != nil {
		return Index{}, fmt.Errorf("%w: %w", ErrFetch, err)
	}
	raw := res.Body
	if res.NotModified {
		if cerr != nil {
			return Index{}, ErrNoIndex
		}
		raw = cachedRaw
	}
	idx, sha, err := c.parseWithRoots(raw, roots, IndexState{Sequence: last.Sequence, PayloadSHA: last.PayloadSHA}, lim)
	if err != nil {
		return Index{}, err
	}
	next := cachedState{Sequence: idx.Sequence, PayloadSHA: sha, ETag: res.ETag}
	if err := c.writeCache(raw, next); err != nil {
		return Index{}, err
	}
	return idx, nil
}

// Cached re-verifies the cached index, so a removed root or an aged-out index
// stops being served without a network call.
func (c *Client) Cached(roots []ed25519.PublicKey, lim Limits) (Index, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	raw, st, err := c.readCache()
	if err != nil {
		return Index{}, err
	}
	idx, _, err := c.parseWithRoots(raw, roots, IndexState{Sequence: st.Sequence, PayloadSHA: st.PayloadSHA}, lim)
	return idx, err
}

// packDoc is the pack container: the raw manifest plus each declared file, base64 encoded.
type packDoc struct {
	Manifest string            `json:"manifest"`
	Files    map[string]string `json:"files"`
	// KeyID and Signature are only set on a pack meant for an offline install.
	KeyID     string `json:"publisher_key_id,omitempty"`
	Signature string `json:"manifest_signature,omitempty"`
}

// EncodePack builds the container bytes a publisher uploads.
func EncodePack(pkg Package) ([]byte, error) {
	d := packDoc{Manifest: base64.StdEncoding.EncodeToString(pkg.ManifestRaw), Files: map[string]string{}}
	for p, b := range pkg.Files {
		d.Files[p] = base64.StdEncoding.EncodeToString(b)
	}
	return json.Marshal(d)
}

// DecodePack parses container bytes already checked against the signed size and hash.
func DecodePack(data []byte) (Package, error) {
	pkg, _, _, err := decodePackDoc(data)
	return pkg, err
}

func decodePackDoc(data []byte) (Package, string, string, error) {
	var d packDoc
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(&d); err != nil {
		return Package{}, "", "", bad("the pack is not a valid container")
	}
	if len(d.Files) > maxPackFiles {
		return Package{}, "", "", fmt.Errorf("%w: too many files", ErrTooLarge)
	}
	man, err := base64.StdEncoding.DecodeString(d.Manifest)
	if err != nil {
		return Package{}, "", "", bad("the pack manifest is not base64")
	}
	pkg := Package{ManifestRaw: man, Files: make(map[string][]byte, len(d.Files))}
	for p, enc := range d.Files {
		b, err := base64.StdEncoding.DecodeString(enc)
		if err != nil {
			return Package{}, "", "", bad("a pack file is not base64")
		}
		pkg.Files[p] = b
	}
	return pkg, d.KeyID, d.Signature, nil
}

// Install downloads the pack for id@version from idx, checks size and hash,
// verifies the manifest against the index, then hands it to the store.
func (c *Client) Install(ctx context.Context, st *Store, idx Index, id, version string, lim Limits) (Installed, error) {
	return c.install(ctx, st, idx, id, version, lim, false)
}

// InstallIfPresent is Install for an add-on that must still be installed when the swap happens.
func (c *Client) InstallIfPresent(ctx context.Context, st *Store, idx Index, id, version string, lim Limits) (Installed, error) {
	return c.install(ctx, st, idx, id, version, lim, true)
}

func (c *Client) install(ctx context.Context, st *Store, idx Index, id, version string, lim Limits, requirePresent bool) (Installed, error) {
	e, ok := idx.Find(id, version)
	if !ok {
		return Installed{}, ErrNotListed
	}
	if r, rev := idx.IsRevoked(e.ID, e.Version, e.ManifestSHA256); rev {
		return Installed{}, fmt.Errorf("%w: %s", ErrRevoked, r.Reason)
	}
	if lim.MaxPackBytes > 0 && e.PackSize > lim.MaxPackBytes {
		return Installed{}, fmt.Errorf("%w: pack_size", ErrTooLarge)
	}
	if len(e.URLs) == 0 {
		return Installed{}, fmt.Errorf("%w: the entry lists no download url", ErrFetch)
	}
	st.SetIndex(idx)
	c.mu.Lock()
	defer c.mu.Unlock()
	var data []byte
	lastErr := ErrFetch
	for _, u := range e.URLs {
		body, err := c.FetchFile(ctx, u, e.PackSize+1)
		if err != nil {
			lastErr = fmt.Errorf("%w: %w", ErrFetch, err)
			continue
		}
		got, err := ReadPack(bytes.NewReader(body), e)
		if err != nil {
			lastErr = err
			continue
		}
		data = got
		break
	}
	if data == nil {
		return Installed{}, lastErr
	}
	pkg, err := DecodePack(data)
	if err != nil {
		return Installed{}, err
	}
	v, err := idx.Verify(e, pkg.ManifestRaw)
	if err != nil {
		return Installed{}, err
	}
	if requirePresent {
		return st.InstallIfPresent(v, pkg)
	}
	return st.Install(v, pkg)
}
