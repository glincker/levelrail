package addons

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Store errors. Callers match with errors.Is.
var (
	ErrStorage      = errors.New("addons: a storage operation failed")
	ErrPointer      = errors.New("addons: the current pointer is unreadable")
	ErrNotInstalled = errors.New("addons: the add-on is not installed")
	ErrNoPrevious   = errors.New("addons: there is no previous version to roll back to")
	ErrIdentity     = errors.New("addons: the pack does not match the verified manifest")
)

// StorageError hides the on-disk path from callers; Detail is for logs only.
type StorageError struct {
	Op  string
	Err error
}

func (e *StorageError) Error() string { return "addons: storage failed: " + e.Op }
func (e *StorageError) Unwrap() error { return e.Err }

// Is matches ErrStorage.
func (e *StorageError) Is(t error) bool { return t == ErrStorage }

// Detail returns the underlying error text, which may hold a path.
func (e *StorageError) Detail() string { return e.Err.Error() }

func storeErr(op string, err error) error { return &StorageError{Op: op, Err: err} }

const (
	pointerFile  = "current.json"
	manifestFile = "addon.yaml"
	filesDir     = "files"
	dirMode      = 0o700
	fileMode     = 0o600
)

// Package is the bytes of one add-on: its manifest and every declared file.
type Package struct {
	ManifestRaw []byte
	Files       map[string][]byte
}

// Installed describes one installed add-on.
type Installed struct {
	Kind           string   `json:"kind"`
	ID             string   `json:"id"`
	Version        string   `json:"version"`
	ManifestSHA256 string   `json:"manifest_sha256"`
	Previous       []string `json:"previous"`
}

// pointer is the only mutable file of an add-on; it is replaced atomically.
type pointer struct {
	Version        string   `json:"version"`
	ManifestSHA256 string   `json:"manifest_sha256"`
	History        []string `json:"history"`
	// Hashes maps each history version to the manifest hash recorded at install.
	Hashes map[string]string `json:"hashes"`
}

// Swept reports one add-on changed by a revocation sweep.
type Swept struct {
	Kind, ID string
	// Version is the new current version, empty when the add-on was removed.
	Version string
	Removed bool
}

// Store keeps verified packs under <data dir>/addons/<kind>/<id>/<version>.
type Store struct {
	root   string
	keep   int
	limits Limits
	mu     sync.Mutex
	rmu    sync.Mutex
	cached *Index
	// writePointer is a field so a test can fail the swap step.
	writePointer func(path string, p pointer) error
}

// NewStore creates the layout under dataDir. keep is how many versions stay on disk, current included.
func NewStore(dataDir string, keep int, lim Limits) (*Store, error) {
	if keep < 1 {
		keep = 2
	}
	root := filepath.Join(dataDir, "addons")
	if err := os.MkdirAll(root, dirMode); err != nil {
		return nil, storeErr("create store", err)
	}
	sweepLeftovers(root)
	return &Store{root: root, keep: keep, limits: lim, writePointer: atomicWritePointer}, nil
}

// Reconfigure applies new settings to the one live store, so a settings change never rebuilds it
// (a rebuild would sweep the staging directory of an install still running).
func (s *Store) Reconfigure(keep int, lim Limits) {
	if keep < 1 {
		keep = 2
	}
	s.mu.Lock()
	s.keep, s.limits = keep, lim
	s.mu.Unlock()
}

// sweepLeftovers removes staging and temp files a crash left behind.
func sweepLeftovers(root string) {
	kinds, _ := os.ReadDir(root)
	for _, k := range kinds {
		ids, _ := os.ReadDir(filepath.Join(root, k.Name()))
		for _, id := range ids {
			dir := filepath.Join(root, k.Name(), id.Name())
			ents, _ := os.ReadDir(dir)
			for _, e := range ents {
				if strings.HasPrefix(e.Name(), ".stage-") || strings.Contains(e.Name(), ".tmp-") {
					_ = os.RemoveAll(filepath.Join(dir, e.Name()))
				}
			}
		}
	}
}

// SetIndex records the last verified index so rollback and reads refuse revoked versions.
func (s *Store) SetIndex(idx Index) {
	s.rmu.Lock()
	s.cached = &idx
	s.rmu.Unlock()
}

func (s *Store) revokedErr(id, version, sha string) error {
	s.rmu.Lock()
	c := s.cached
	s.rmu.Unlock()
	if c == nil {
		return nil
	}
	if r, ok := c.IsRevoked(id, version, sha); ok {
		return fmt.Errorf("%w: %s", ErrRevoked, r.Reason)
	}
	return nil
}

func loadPointer(path string) (pointer, error) {
	p, err := readPointer(path)
	if err == nil {
		return p, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return pointer{}, ErrNotInstalled
	}
	return pointer{}, ErrPointer
}

func (s *Store) addonDir(kind, id string) (string, error) {
	if _, ok := kindExt[kind]; !ok {
		return "", fmt.Errorf("%w: %q", ErrUnknownKind, kind)
	}
	if !idPattern.MatchString(id) {
		return "", bad("id %q is malformed", id)
	}
	return filepath.Join(s.root, kind, id), nil
}

// Install writes a verified pack to a staging directory, re-checks every
// file by hash, then swaps the current pointer. Any failure leaves the
// previous version current and no staging data behind.
func (s *Store) Install(v Verified, pkg Package) (Installed, error) {
	return s.install(v, pkg, false)
}

// InstallIfPresent is Install for an unattended update: it refuses with ErrNotInstalled when the add-on was
// removed meanwhile, so an update can never bring back something an operator deleted.
func (s *Store) InstallIfPresent(v Verified, pkg Package) (Installed, error) {
	return s.install(v, pkg, true)
}

func (s *Store) install(v Verified, pkg Package, requirePresent bool) (Installed, error) {
	if v.id == "" {
		return Installed{}, ErrIdentity
	}
	sum := sha256.Sum256(pkg.ManifestRaw)
	if hex.EncodeToString(sum[:]) != v.manifestSHA {
		return Installed{}, fmt.Errorf("%w: manifest bytes changed after verification", ErrIdentity)
	}
	m, err := ParseManifest(pkg.ManifestRaw, s.limits)
	if err != nil {
		return Installed{}, err
	}
	if m.ID != v.id || m.Kind != v.kind || m.Version != v.version {
		return Installed{}, ErrIdentity
	}
	if len(pkg.Files) != len(m.Files) {
		return Installed{}, fmt.Errorf("%w: pack has %d files, manifest lists %d", ErrHash, len(pkg.Files), len(m.Files))
	}
	for _, f := range m.Files {
		data, ok := pkg.Files[f.Path]
		if !ok {
			return Installed{}, fmt.Errorf("%w: %s is missing", ErrHash, f.Path)
		}
		if err := m.VerifyFile(f, data); err != nil {
			return Installed{}, err
		}
	}
	base, err := s.addonDir(m.Kind, m.ID)
	if err != nil {
		return Installed{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if requirePresent {
		if _, err := loadPointer(filepath.Join(base, pointerFile)); err != nil {
			return Installed{}, err
		}
	}
	if err := os.MkdirAll(base, dirMode); err != nil {
		return Installed{}, storeErr("create add-on dir", err)
	}
	stage, err := os.MkdirTemp(base, ".stage-")
	if err != nil {
		return Installed{}, storeErr("stage", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(stage)
		}
	}()
	if err := writePack(stage, pkg); err != nil {
		return Installed{}, err
	}
	final := filepath.Join(base, m.Version)
	prev, err := loadPointer(filepath.Join(base, pointerFile))
	if err != nil && !errors.Is(err, ErrNotInstalled) {
		return Installed{}, err
	}
	if _, err := os.Stat(final); err == nil {
		return Installed{}, bad("version %s is already on disk", m.Version)
	}
	if err := os.Rename(stage, final); err != nil {
		return Installed{}, storeErr("place version", err)
	}
	if err := syncDir(base); err != nil {
		_ = os.RemoveAll(final)
		return Installed{}, storeErr("sync add-on dir", err)
	}
	next := pointer{Version: m.Version, ManifestSHA256: v.manifestSHA, Hashes: map[string]string{}}
	if prev.Version != "" {
		next.History = append([]string{prev.Version}, prev.History...)
		for h, sum := range prev.Hashes {
			next.Hashes[h] = sum
		}
		next.Hashes[prev.Version] = prev.ManifestSHA256
	}
	if err := s.writePointer(filepath.Join(base, pointerFile), next); err != nil {
		_ = os.RemoveAll(final)
		return Installed{}, storeErr("swap current", err)
	}
	committed = true
	s.prune(base, &next)
	return toInstalled(m.Kind, m.ID, next), nil
}

func writePack(dir string, pkg Package) error {
	dirs := map[string]bool{dir: true}
	if err := writeFileSync(filepath.Join(dir, manifestFile), pkg.ManifestRaw); err != nil {
		return storeErr("write manifest", err)
	}
	for rel, data := range pkg.Files {
		dst := filepath.Join(dir, filesDir, filepath.FromSlash(rel))
		for d := filepath.Dir(dst); d != dir; d = filepath.Dir(d) {
			dirs[d] = true
		}
		if err := os.MkdirAll(filepath.Dir(dst), dirMode); err != nil {
			return storeErr("write file", err)
		}
		if err := writeFileSync(dst, data); err != nil {
			return storeErr("write file", err)
		}
	}
	for d := range dirs {
		if err := syncDir(d); err != nil {
			return storeErr("sync stage", err)
		}
	}
	return nil
}

func writeFileSync(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode) //nolint:gosec // path built from validated ids and manifest paths
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func syncDir(dir string) error {
	d, err := os.Open(dir) //nolint:gosec // path built from validated ids
	if err != nil {
		return err
	}
	if err := d.Sync(); err != nil {
		_ = d.Close()
		return err
	}
	return d.Close()
}

// prune drops versions beyond keep and trims the history to match.
func (s *Store) prune(base string, p *pointer) {
	if len(p.History) > s.keep-1 {
		for _, v := range p.History[s.keep-1:] {
			_ = os.RemoveAll(filepath.Join(base, v))
		}
		p.History = p.History[:s.keep-1]
		for h := range p.Hashes {
			if !containsStr(p.History, h) {
				delete(p.Hashes, h)
			}
		}
		_ = s.writePointer(filepath.Join(base, pointerFile), *p)
	}
}

func containsStr(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

// Rollback flips current to the newest previous version.
func (s *Store) Rollback(kind, id string) (Installed, error) {
	base, err := s.addonDir(kind, id)
	if err != nil {
		return Installed{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := loadPointer(filepath.Join(base, pointerFile))
	if err != nil {
		return Installed{}, err
	}
	if len(cur.History) == 0 {
		return Installed{}, ErrNoPrevious
	}
	target := cur.History[0]
	want := cur.Hashes[target]
	raw, err := os.ReadFile(filepath.Join(base, target, manifestFile)) //nolint:gosec // path built from validated ids and manifest paths
	if err != nil {
		return Installed{}, storeErr("read previous version", err)
	}
	if sum := sha256.Sum256(raw); !sha256Pattern.MatchString(want) || hex.EncodeToString(sum[:]) != want {
		return Installed{}, fmt.Errorf("%w: previous manifest", ErrHash)
	}
	if err := s.revokedErr(id, target, want); err != nil {
		return Installed{}, err
	}
	next := pointer{Version: target, ManifestSHA256: want, History: append(append([]string{}, cur.History[1:]...), cur.Version), Hashes: map[string]string{}}
	for h, sum := range cur.Hashes {
		if h != target {
			next.Hashes[h] = sum
		}
	}
	next.Hashes[cur.Version] = cur.ManifestSHA256
	if err := s.writePointer(filepath.Join(base, pointerFile), next); err != nil {
		return Installed{}, storeErr("swap current", err)
	}
	return toInstalled(kind, id, next), nil
}

// Sweep records idx and disables every installed version it revokes: current
// falls back to the newest unrevoked version, or the add-on is removed.
func (s *Store) Sweep(idx Index) ([]Swept, error) {
	s.SetIndex(idx)
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Swept{}
	for kind := range kindExt {
		ents, err := os.ReadDir(filepath.Join(s.root, kind))
		if err != nil {
			continue
		}
		for _, e := range ents {
			if !e.IsDir() || !idPattern.MatchString(e.Name()) {
				continue
			}
			sw, changed, err := s.sweepOne(idx, kind, e.Name())
			if err != nil {
				return out, err
			}
			if changed {
				out = append(out, sw)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kind+out[i].ID < out[j].Kind+out[j].ID })
	return out, nil
}

func (s *Store) sweepOne(idx Index, kind, id string) (Swept, bool, error) {
	base := filepath.Join(s.root, kind, id)
	cur, err := readPointer(filepath.Join(base, pointerFile))
	if err != nil {
		return Swept{}, false, nil
	}
	type ver struct{ v, sha string }
	all := []ver{{cur.Version, cur.ManifestSHA256}}
	for _, h := range cur.History {
		all = append(all, ver{h, cur.Hashes[h]})
	}
	var keep []ver
	for _, x := range all {
		if _, bad := idx.IsRevoked(id, x.v, x.sha); bad {
			continue
		}
		keep = append(keep, x)
	}
	if len(keep) == len(all) {
		return Swept{}, false, nil
	}
	if len(keep) == 0 {
		if err := os.Remove(filepath.Join(base, pointerFile)); err != nil {
			return Swept{}, false, storeErr("remove revoked add-on", err)
		}
		_ = os.RemoveAll(base)
		return Swept{Kind: kind, ID: id, Removed: true}, true, nil
	}
	next := pointer{Version: keep[0].v, ManifestSHA256: keep[0].sha, Hashes: map[string]string{}}
	for _, x := range keep[1:] {
		next.History = append(next.History, x.v)
		next.Hashes[x.v] = x.sha
	}
	if err := s.writePointer(filepath.Join(base, pointerFile), next); err != nil {
		return Swept{}, false, storeErr("swap current", err)
	}
	for _, x := range all {
		if x.v != next.Version && !containsStr(next.History, x.v) {
			_ = os.RemoveAll(filepath.Join(base, x.v))
		}
	}
	return Swept{Kind: kind, ID: id, Version: next.Version}, true, nil
}

// Remove deletes every version of an add-on.
func (s *Store) Remove(kind, id string) error {
	base, err := s.addonDir(kind, id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(filepath.Join(base, pointerFile)); err != nil {
		return ErrNotInstalled
	}
	// Pointer goes first so a half-removed add-on never reads as installed.
	if err := os.Remove(filepath.Join(base, pointerFile)); err != nil {
		return storeErr("remove add-on", err)
	}
	if err := os.RemoveAll(base); err != nil {
		return storeErr("remove add-on", err)
	}
	return nil
}

// List returns every installed add-on, sorted by kind then id.
func (s *Store) List() ([]Installed, error) {
	out := []Installed{}
	for kind := range kindExt {
		entries, err := os.ReadDir(filepath.Join(s.root, kind))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || !idPattern.MatchString(e.Name()) {
				continue
			}
			p, err := readPointer(filepath.Join(s.root, kind, e.Name(), pointerFile))
			if err != nil {
				continue
			}
			out = append(out, toInstalled(kind, e.Name(), p))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// ReadFile returns one declared file of the current version, re-checked
// against the manifest hash so on-disk tampering is never served.
func (s *Store) ReadFile(kind, id, rel string) ([]byte, error) {
	base, err := s.addonDir(kind, id)
	if err != nil {
		return nil, err
	}
	if err := checkPath(rel); err != nil {
		return nil, err
	}
	p, err := loadPointer(filepath.Join(base, pointerFile))
	if err != nil {
		return nil, err
	}
	if err := s.revokedErr(id, p.Version, p.ManifestSHA256); err != nil {
		return nil, err
	}
	dir := filepath.Join(base, p.Version)
	raw, err := os.ReadFile(filepath.Join(dir, manifestFile)) //nolint:gosec // path built from validated ids and manifest paths
	if err != nil {
		return nil, storeErr("read manifest", err)
	}
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != p.ManifestSHA256 {
		return nil, fmt.Errorf("%w: manifest on disk", ErrHash)
	}
	m, err := ParseManifest(raw, s.limits)
	if err != nil {
		return nil, err
	}
	f, ok := m.FileByPath(rel)
	if !ok {
		return nil, fmt.Errorf("%w: %q is not a declared file", ErrUnsafePath, rel)
	}
	data, err := os.ReadFile(filepath.Join(dir, filesDir, filepath.FromSlash(rel))) //nolint:gosec // path built from validated ids and manifest paths
	if err != nil {
		return nil, storeErr("read file", err)
	}
	if err := m.VerifyFile(f, data); err != nil {
		return nil, err
	}
	return data, nil
}

func toInstalled(kind, id string, p pointer) Installed {
	prev := p.History
	if prev == nil {
		prev = []string{}
	}
	return Installed{Kind: kind, ID: id, Version: p.Version, ManifestSHA256: p.ManifestSHA256, Previous: prev}
}

func readPointer(path string) (pointer, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // path built from validated ids and manifest paths
	if err != nil {
		return pointer{}, err
	}
	var p pointer
	if err := json.Unmarshal(raw, &p); err != nil || !versionPattern.MatchString(p.Version) {
		return pointer{}, ErrPointer
	}
	for _, h := range p.History {
		if !versionPattern.MatchString(h) || strings.Contains(h, "/") || !sha256Pattern.MatchString(p.Hashes[h]) {
			return pointer{}, ErrPointer
		}
	}
	return p, nil
}

// atomicWritePointer replaces the pointer with a rename so a crash leaves the old or the new one, never a torn file.
func atomicWritePointer(path string, p pointer) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	var rnd [6]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return err
	}
	tmp := path + ".tmp-" + hex.EncodeToString(rnd[:])
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode) //nolint:gosec // tmp is the pointer path plus a random suffix
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return syncDir(filepath.Dir(path))
}
