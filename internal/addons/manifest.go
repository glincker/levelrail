// Package addons holds signed data packs (languages, themes, template packs,
// docs, backgrounds): files only, verified by hash and schema, never executed.
package addons

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/kit/semver"
)

// Pack kinds. Anything else is refused, including code kinds, which stay in
// the out-of-process plugin runtime.
const (
	KindLanguage     = "language"
	KindTheme        = "theme"
	KindTemplatePack = "template_pack"
	KindDocs         = "docs"
	KindBackground   = "background"
)

// ManifestAPIVersion is the manifest schema version this build accepts.
const ManifestAPIVersion = 1

// Failures. Callers match with errors.Is.
var (
	ErrManifest    = errors.New("addons: the manifest is invalid")
	ErrUnknownKind = errors.New("addons: the add-on kind is not supported")
	ErrUnsafePath  = errors.New("addons: a file path is not allowed")
	ErrTooLarge    = errors.New("addons: the pack is larger than the allowed size")
	ErrHash        = errors.New("addons: a file does not match its declared hash or size")
	ErrContent     = errors.New("addons: a file has content that is not allowed")
)

// Hard ceilings. Operator limits (Limits) can only go below these.
const (
	maxManifestBytes = 64 << 10
	hardMaxFiles     = 2048
	hardMaxFileBytes = 8 << 20
	hardMaxPackBytes = 64 << 20
	maxPathLen       = 200
	maxPathDepth     = 4
)

var (
	idPattern      = regexp.MustCompile(`^[a-z][a-z0-9-]{1,39}$`)
	versionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]{1,20})?$`)
	// Language tag shape only (en, pt-BR, zh-Hans-CN); not a registry lookup.
	localePattern = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8}){0,2}$`)
	// Namespace is the file stem of a language file, so it must be a plain word.
	namespacePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,39}$`)
	sha256Pattern    = lazyre.New(`^[0-9a-f]{64}$`)
	tokenName        = lazyre.New(`^[a-z][a-z0-9-]{0,63}$`)
	tokenColor       = lazyre.New(`^(#[0-9a-fA-F]{3,8}|(rgb|rgba|hsl|hsla|oklch|oklab)\([0-9a-zA-Z .,%/+-]{1,60}\))$`)
	tokenLength      = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?(px|rem|em|%|vh|vw)?$`)
)

// deniedExt is refused even when an operator allow list names it, so no
// setting can make a pack carry something a browser or host would run.
var deniedExt = map[string]bool{
	".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".html": true, ".htm": true,
	".xhtml": true, ".svg": true, ".css": true, ".wasm": true, ".sh": true, ".bash": true,
	".exe": true, ".dll": true, ".so": true, ".dylib": true, ".bat": true, ".cmd": true,
	".ps1": true, ".py": true, ".php": true, ".jar": true, ".node": true,
}

// kindExt is the widest extension set each kind may ever carry.
var kindExt = map[string][]string{
	KindLanguage:     {".json"},
	KindTheme:        {".json"},
	KindTemplatePack: {".json", ".md", ".yml", ".yaml", ".png", ".webp"},
	KindDocs:         {".md", ".json", ".png", ".webp"},
	KindBackground:   {".png", ".webp", ".json"},
}

// Limits are the operator-tunable ceilings, seeded from runtime settings by the caller.
type Limits struct {
	MaxPackBytes int64
	MaxFiles     int
	MaxFileBytes int64
	// AllowedExt narrows the per-kind set; it can never widen it.
	AllowedExt []string
	// IndexMaxAge is the oldest generated_at an index may carry; zero skips the check.
	// The runtime setting feeds it, there is no built-in value.
	IndexMaxAge time.Duration
}

// DefaultLimits seeds Limits when no setting overrides them.
func DefaultLimits() Limits {
	return Limits{
		MaxPackBytes: 32 << 20,
		MaxFiles:     512,
		MaxFileBytes: hardMaxFileBytes,
		AllowedExt:   []string{".json", ".md", ".yml", ".yaml", ".png", ".webp"},
	}
}

func (l Limits) clamped() Limits {
	if l.MaxPackBytes <= 0 || l.MaxPackBytes > hardMaxPackBytes {
		l.MaxPackBytes = hardMaxPackBytes
	}
	if l.MaxFiles <= 0 || l.MaxFiles > hardMaxFiles {
		l.MaxFiles = hardMaxFiles
	}
	if l.MaxFileBytes <= 0 || l.MaxFileBytes > hardMaxFileBytes {
		l.MaxFileBytes = hardMaxFileBytes
	}
	return l
}

// File is one declared pack file.
type File struct {
	Path   string `yaml:"path"`
	SHA256 string `yaml:"sha256"`
	Size   int64  `yaml:"size"`
}

// Entry holds the per-kind fields. Fields that do not belong to the kind are refused.
type Entry struct {
	Locale    string   `yaml:"locale,omitempty"`
	Dir       string   `yaml:"dir,omitempty"`
	Tokens    string   `yaml:"tokens,omitempty"`
	Modes     []string `yaml:"modes,omitempty"`
	Templates []string `yaml:"templates,omitempty"`
	Index     string   `yaml:"index,omitempty"`
	Image     string   `yaml:"image,omitempty"`
}

// Manifest is addon.yaml.
type Manifest struct {
	APIVersion   int      `yaml:"api_version"`
	ID           string   `yaml:"id"`
	Kind         string   `yaml:"kind"`
	Version      string   `yaml:"version"`
	MinLevelrail string   `yaml:"min_levelrail"`
	Publisher    string   `yaml:"publisher"`
	Capabilities []string `yaml:"capabilities,omitempty"`
	Entry        Entry    `yaml:"entry"`
	Files        []File   `yaml:"files"`
}

// ParseManifest decodes and validates addon.yaml. Unknown fields are an error
// so a typo can never silently drop a restriction.
func ParseManifest(raw []byte, lim Limits) (Manifest, error) {
	if len(raw) == 0 || len(raw) > maxManifestBytes {
		return Manifest{}, fmt.Errorf("%w: must be 1 to %d bytes", ErrManifest, maxManifestBytes)
	}
	var m Manifest
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("%w: %w", ErrManifest, err)
	}
	if err := m.validate(lim.clamped()); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

func bad(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrManifest, fmt.Sprintf(format, a...))
}

func (m *Manifest) validate(lim Limits) error {
	if m.APIVersion != ManifestAPIVersion {
		return bad("api_version must be %d", ManifestAPIVersion)
	}
	if _, ok := kindExt[m.Kind]; !ok {
		return fmt.Errorf("%w: %q", ErrUnknownKind, m.Kind)
	}
	if !idPattern.MatchString(m.ID) || !idPattern.MatchString(m.Publisher) {
		return bad("id and publisher must match %s", idPattern)
	}
	if !versionPattern.MatchString(m.Version) {
		return bad("version must look like 1.2.3 or 1.2.3-1")
	}
	if _, ok := semver.Compare(m.MinLevelrail, m.MinLevelrail); !ok {
		return bad("min_levelrail must be a release version")
	}
	if len(m.Capabilities) > 0 {
		return bad("data packs take no capabilities")
	}
	files, err := m.validateFiles(lim)
	if err != nil {
		return err
	}
	return m.validateEntry(files)
}

func (m *Manifest) validateFiles(lim Limits) (map[string]File, error) {
	if len(m.Files) == 0 || len(m.Files) > lim.MaxFiles {
		return nil, fmt.Errorf("%w: a pack lists 1 to %d files", ErrTooLarge, lim.MaxFiles)
	}
	allowed := map[string]bool{}
	for _, e := range lim.AllowedExt {
		allowed[strings.ToLower(e)] = true
	}
	kindOK := map[string]bool{}
	for _, e := range kindExt[m.Kind] {
		kindOK[e] = true
	}
	files := make(map[string]File, len(m.Files))
	folded := map[string]bool{}
	var total int64
	for _, f := range m.Files {
		if err := checkPath(f.Path); err != nil {
			return nil, err
		}
		ext := strings.ToLower(path.Ext(f.Path))
		if deniedExt[ext] || !kindOK[ext] || !allowed[ext] {
			return nil, fmt.Errorf("%w: %q has an extension a %s pack may not carry", ErrUnsafePath, f.Path, m.Kind)
		}
		if m.Kind == KindLanguage && (strings.Contains(f.Path, "/") || !namespacePattern.MatchString(strings.TrimSuffix(f.Path, ext))) {
			return nil, fmt.Errorf("%w: %q is not a namespace file name", ErrUnsafePath, f.Path)
		}
		key := strings.ToLower(f.Path)
		if folded[key] {
			return nil, bad("file %q is listed twice", f.Path)
		}
		folded[key] = true
		if !sha256Pattern.MatchString(f.SHA256) {
			return nil, bad("file %q needs a lowercase sha256 hex digest", f.Path)
		}
		if f.Size < 1 || f.Size > lim.MaxFileBytes {
			return nil, fmt.Errorf("%w: file %q is %d bytes (1 to %d)", ErrTooLarge, f.Path, f.Size, lim.MaxFileBytes)
		}
		total += f.Size
		if total > lim.MaxPackBytes {
			return nil, fmt.Errorf("%w: files total more than %d bytes", ErrTooLarge, lim.MaxPackBytes)
		}
		files[f.Path] = f
	}
	return files, nil
}

// checkPath refuses anything that is not a short, relative, clean, visible path.
func checkPath(p string) error {
	fail := func(why string) error { return fmt.Errorf("%w: %q %s", ErrUnsafePath, p, why) }
	if p == "" || len(p) > maxPathLen {
		return fail("is empty or too long")
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f || r == '\\' || r == ':' || r > 0x7e {
			return fail("has a forbidden character")
		}
	}
	if strings.HasPrefix(p, "/") || path.Clean(p) != p {
		return fail("is not a clean relative path")
	}
	segs := strings.Split(p, "/")
	if len(segs) > maxPathDepth {
		return fail("is nested too deep")
	}
	for _, s := range segs {
		if s == "" || s == "." || s == ".." || strings.HasPrefix(s, ".") {
			return fail("has a hidden or traversal segment")
		}
	}
	return nil
}

func (m *Manifest) validateEntry(files map[string]File) error {
	e := m.Entry
	has := func(p string) bool { _, ok := files[p]; return ok }
	empty := func(extra ...bool) bool {
		for _, b := range extra {
			if b {
				return false
			}
		}
		return true
	}
	switch m.Kind {
	case KindLanguage:
		if !localePattern.MatchString(e.Locale) {
			return bad("entry.locale is not a valid language tag")
		}
		if e.Dir != "ltr" && e.Dir != "rtl" {
			return bad("entry.dir must be ltr or rtl")
		}
		if !empty(e.Tokens != "", len(e.Modes) > 0, len(e.Templates) > 0, e.Index != "", e.Image != "") {
			return bad("a language entry takes only locale and dir")
		}
	case KindTheme:
		if !has(e.Tokens) {
			return bad("entry.tokens must name a listed file")
		}
		if len(e.Modes) == 0 || len(e.Modes) > 3 {
			return bad("entry.modes lists 1 to 3 modes")
		}
		for _, md := range e.Modes {
			if md != "light" && md != "dark" && md != "oled" {
				return bad("entry.modes has unknown mode %q", md)
			}
		}
		if !empty(e.Locale != "", e.Dir != "", len(e.Templates) > 0, e.Index != "", e.Image != "") {
			return bad("a theme entry takes only tokens and modes")
		}
	case KindTemplatePack:
		if len(e.Templates) == 0 || len(e.Templates) > 200 {
			return bad("entry.templates lists 1 to 200 directories")
		}
		for _, t := range e.Templates {
			if err := checkPath(t); err != nil {
				return err
			}
		}
		if !empty(e.Locale != "", e.Dir != "", e.Tokens != "", len(e.Modes) > 0, e.Index != "", e.Image != "") {
			return bad("a template pack entry takes only templates")
		}
	case KindDocs:
		if !has(e.Index) {
			return bad("entry.index must name a listed file")
		}
		if !empty(e.Locale != "", e.Dir != "", e.Tokens != "", len(e.Modes) > 0, len(e.Templates) > 0, e.Image != "") {
			return bad("a docs entry takes only index")
		}
	case KindBackground:
		if !has(e.Image) {
			return bad("entry.image must name a listed file")
		}
		if !empty(e.Locale != "", e.Dir != "", e.Tokens != "", len(e.Modes) > 0, len(e.Templates) > 0, e.Index != "") {
			return bad("a background entry takes only image")
		}
	}
	return nil
}

// FileByPath returns the declared file.
func (m *Manifest) FileByPath(p string) (File, bool) {
	for _, f := range m.Files {
		if f.Path == p {
			return f, true
		}
	}
	return File{}, false
}

// VerifyFile checks bytes against the declared size and hash, then the
// content rules for the kind. It is the only gate between pack bytes and disk.
func (m *Manifest) VerifyFile(f File, data []byte) error {
	sum := sha256.Sum256(data)
	if int64(len(data)) != f.Size || hex.EncodeToString(sum[:]) != f.SHA256 {
		return fmt.Errorf("%w: %s", ErrHash, f.Path)
	}
	if err := checkContent(m.Kind, f.Path, data, f.Path == m.Entry.Tokens); err != nil {
		return err
	}
	return nil
}

const manifestSigPrefix = "addon-manifest-v1"

// ManifestSignedMessage is the byte string a publisher signs: a domain tag and
// the sha256 of the manifest bytes as shipped.
func ManifestSignedMessage(manifestRaw []byte) []byte {
	sum := sha256.Sum256(manifestRaw)
	return []byte(manifestSigPrefix + "\n" + hex.EncodeToString(sum[:]))
}

// SignManifest produces the detached addon.sig content.
func SignManifest(priv ed25519.PrivateKey, manifestRaw []byte) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, ManifestSignedMessage(manifestRaw)))
}

func verifyManifestSig(pub ed25519.PublicKey, manifestRaw []byte, sigB64 string) error {
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sigB64))
	if err != nil || len(sig) != ed25519.SignatureSize || len(pub) != ed25519.PublicKeySize {
		return ErrBadSignature
	}
	if !ed25519.Verify(pub, ManifestSignedMessage(manifestRaw), sig) {
		return ErrBadSignature
	}
	return nil
}

// ErrBadSignature means a detached manifest signature did not verify.
var ErrBadSignature = errors.New("addons: the manifest signature does not verify")
