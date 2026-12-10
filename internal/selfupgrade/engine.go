package selfupgrade

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// EngineFile is the engine name beside the server binary; it matches core.BundledName.
const EngineFile = "levelrail-core"

// DefaultEngineRegistry is the public package registry the engine is published to.
const DefaultEngineRegistry = "https://registry.npmjs.org"

const (
	engineStamp = EngineFile + ".version"
	engineError = EngineFile + ".error"
)

var (
	engineSet     = []string{EngineFile, EngineFile + ".sig", engineStamp}
	engineVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)
)

// EngineUpdater moves the optional decision engine along with the server binary.
type EngineUpdater interface {
	// Stage downloads the engine pinned for release without touching the live one.
	Stage(ctx context.Context, release string) error
	// Install swaps a staged engine in and keeps the old one; Revert and Commit end that.
	Install() error
	Revert() error
	Commit()
}

// EngineDelivery fetches the engine pinned for a release into Dir. The server's
// own signature check at start stays the trust root; this only checks integrity.
type EngineDelivery struct {
	Dir  string
	Arch string
	// Registry is the package registry base URL, https unless Fetcher.AllowHTTP.
	Registry string
	// PinURL returns where release names its engine version.
	PinURL func(release string) string
	// Version overrides the pin when set.
	Version string
	Fetcher Fetcher
	Limits  Limits

	staged bool
}

// EngineNote returns the last delivery failure recorded in dir, or "".
func EngineNote(dir string) string {
	// ref: 90095e3a5b5e
	raw, err := os.ReadFile(filepath.Join(dir, engineError)) //nolint:gosec // fixed name beside the executable
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(string(raw), "\n")
	return strings.TrimSpace(line)
}

// Current reports whether the engine for release was already delivered.
func (e *EngineDelivery) Current(release string) bool {
	raw, err := os.ReadFile(filepath.Join(e.Dir, engineStamp)) //nolint:gosec // fixed name beside the executable
	fields := strings.Fields(string(raw))
	if err != nil || len(fields) != 2 || fields[0] != release {
		return false
	}
	_, err = os.Stat(filepath.Join(e.Dir, EngineFile))
	return err == nil
}

// Ensure delivers the engine for release unless it is already in place.
func (e *EngineDelivery) Ensure(ctx context.Context, release string) error {
	if e.Current(release) {
		return nil
	}
	if err := e.Stage(ctx, release); err != nil {
		return err
	}
	if err := e.Install(); err != nil {
		return err
	}
	e.Commit()
	return nil
}

// Stage downloads and verifies the engine for release beside the live one.
func (e *EngineDelivery) Stage(ctx context.Context, release string) error {
	e.staged = false
	e.removeSuffix(".prev", ".none", ".new")
	version, err := e.stage(ctx, release)
	if err == nil {
		e.staged = version != ""
		return nil
	}
	e.removeSuffix(".new")
	msg := "the decision engine for " + release + " could not be fetched"
	if version != "" {
		msg = "decision engine " + version + " could not be fetched"
	}
	if _, serr := os.Stat(filepath.Join(e.Dir, EngineFile)); serr == nil {
		msg += "; the previous copy is still in use"
	}
	_ = os.WriteFile(filepath.Join(e.Dir, engineError), []byte(msg+"\n"), 0o644) //nolint:gosec // holds no secrets, read by the server
	return fmt.Errorf("%s: %w", msg, err)
}

// stage returns the version it worked on, empty when the release pins none.
func (e *EngineDelivery) stage(ctx context.Context, release string) (string, error) {
	if !ValidTag(release) {
		return "", fmt.Errorf("refusing unsafe release tag %q", release)
	}
	tmp, err := os.MkdirTemp("", "levelrail-engine-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	version := strings.TrimSpace(e.Version)
	if version == "" {
		pin := filepath.Join(tmp, "pin")
		status, err := e.download(ctx, e.PinURL(release), pin, smallMaxBytes)
		if status == http.StatusNotFound {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("read engine pin: %w", err)
		}
		raw, err := os.ReadFile(pin) //nolint:gosec // private temp file
		if err != nil {
			return "", err
		}
		if version = strings.TrimSpace(string(raw)); version == "" {
			return "", nil
		}
	}
	if !engineVersion.MatchString(version) {
		return "", errors.New("unusable engine version")
	}

	arch := e.Arch
	if arch == "amd64" {
		arch = "x64"
	}
	meta := filepath.Join(tmp, "meta.json")
	metaURL := strings.TrimRight(e.Registry, "/") + "/@levelrail/core-linux-" + url.PathEscape(arch) + "/" + url.PathEscape(version)
	if _, err := e.download(ctx, metaURL, meta, smallMaxBytes); err != nil {
		return version, fmt.Errorf("read package metadata: %w", err)
	}
	raw, err := os.ReadFile(meta) //nolint:gosec // private temp file
	if err != nil {
		return version, err
	}
	var pkg struct {
		Dist struct {
			Integrity string `json:"integrity"`
			Tarball   string `json:"tarball"`
		} `json:"dist"`
	}
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return version, fmt.Errorf("read package metadata: %w", err)
	}
	want, ok := strings.CutPrefix(pkg.Dist.Integrity, "sha512-")
	if !ok {
		return version, errors.New("package has no sha512 integrity")
	}
	tarball := filepath.Join(tmp, "engine.tgz")
	if _, err := e.download(ctx, pkg.Dist.Tarball, tarball, defaultMaxBytes); err != nil {
		return version, fmt.Errorf("download package: %w", err)
	}
	if err := checkIntegrity(tarball, want); err != nil {
		return version, err
	}
	if err := extractEngine(tarball, e.Dir); err != nil {
		return version, err
	}
	stamp := []byte(release + " " + version + "\n")
	return version, os.WriteFile(filepath.Join(e.Dir, engineStamp+".new"), stamp, 0o644) //nolint:gosec // holds no secrets
}

func (e *EngineDelivery) download(ctx context.Context, u, dest string, limit int64) (int, error) {
	parsed, err := url.Parse(u)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && (!e.Fetcher.AllowHTTP || parsed.Scheme != "http")) {
		return 0, errors.New("engine URL must be https")
	}
	l := e.Limits
	if l.Stall <= 0 || l.Deadline <= 0 {
		l = DefaultLimits()
	}
	ctx, cancel := context.WithTimeout(ctx, l.Deadline)
	defer cancel()
	return get(ctx, e.Fetcher.client(), u, dest, limit, 0o600, l.Stall, nil)
}

func checkIntegrity(path, want string) error {
	f, err := os.Open(path) //nolint:gosec // private temp file
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	h := sha512.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if base64.StdEncoding.EncodeToString(h.Sum(nil)) != want {
		return errors.New("package does not match its published sha512")
	}
	return nil
}

// extractEngine writes only the binary and its signature, as .new files in dir.
func extractEngine(tarball, dir string) error {
	f, err := os.Open(tarball) //nolint:gosec // private temp file
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("open package: %w", err)
	}
	want := map[string]os.FileMode{EngineFile: 0o755, EngineFile + ".sig": 0o644}
	for tr := tar.NewReader(gz); len(want) > 0; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return errors.New("package lacks the engine or its signature")
		}
		if err != nil {
			return fmt.Errorf("read package: %w", err)
		}
		name, inBin := strings.CutPrefix(h.Name, "package/bin/")
		mode, ok := want[name]
		if !inBin || !ok || h.Typeflag != tar.TypeReg || h.Size <= 0 || h.Size > defaultMaxBytes {
			continue
		}
		delete(want, name)
		if err := writeEntry(filepath.Join(dir, filepath.Base(name)+".new"), mode, tr, h.Size); err != nil {
			return err
		}
	}
	return nil
}

func writeEntry(dst string, mode os.FileMode, r io.Reader, size int64) error {
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode) //nolint:gosec // dst is a fixed engine file name
	if err != nil {
		return err
	}
	_, err = io.CopyN(out, r, size)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// Install renames the staged files over the live ones, keeping the old as .prev.
// A ".none" marker records that there was nothing to keep.
func (e *EngineDelivery) Install() error {
	if !e.staged {
		return nil
	}
	for _, name := range engineSet {
		live := filepath.Join(e.Dir, name)
		err := os.Link(live, live+".prev")
		if errors.Is(err, fs.ErrNotExist) {
			err = os.WriteFile(live+".none", nil, 0o600)
		}
		if err == nil {
			err = os.Rename(live+".new", live)
		}
		if err != nil {
			return errors.Join(fmt.Errorf("install decision engine: %w", err), e.Revert())
		}
	}
	e.staged = false
	_ = os.Remove(filepath.Join(e.Dir, engineError))
	return nil
}

// Revert puts back what Install replaced. It reads only the disk, so it also
// works after the installing process died, and does nothing otherwise.
func (e *EngineDelivery) Revert() error {
	var errs []error
	for _, name := range engineSet {
		live := filepath.Join(e.Dir, name)
		if _, err := os.Stat(live + ".prev"); err == nil {
			errs = append(errs, os.Rename(live+".prev", live))
		} else if _, err := os.Stat(live + ".none"); err == nil {
			if err := os.Remove(live); err != nil && !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, err)
			}
		}
	}
	e.removeSuffix(".prev", ".none", ".new")
	return errors.Join(errs...)
}

// Commit drops the kept copies.
func (e *EngineDelivery) Commit() { e.removeSuffix(".prev", ".none", ".new") }

func (e *EngineDelivery) removeSuffix(suffixes ...string) {
	for _, name := range engineSet {
		for _, s := range suffixes {
			_ = os.Remove(filepath.Join(e.Dir, name+s))
		}
	}
}

const engineSkipped = "optional decision engine not updated, the upgrade continues"

func (d Deps) stageEngine(ctx context.Context, release string) {
	if d.Engine == nil {
		return
	}
	if err := d.Engine.Stage(ctx, release); err != nil {
		d.log().Warn(engineSkipped, slog.String("error", err.Error()))
	}
}

func (d Deps) installEngine() {
	if d.Engine == nil {
		return
	}
	if err := d.Engine.Install(); err != nil {
		d.log().Warn(engineSkipped, slog.String("error", err.Error()))
	}
}

func (d Deps) revertEngine() {
	if d.Engine == nil {
		return
	}
	if err := d.Engine.Revert(); err != nil {
		d.log().Warn("previous decision engine not restored", slog.String("error", err.Error()))
	}
}

func (d Deps) commitEngine() {
	if d.Engine != nil {
		d.Engine.Commit()
	}
}
