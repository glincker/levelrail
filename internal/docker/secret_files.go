package docker

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/moby/moby/api/types/mount"
)

// SecretFile is one secret variable delivered as a file instead of an env entry.
type SecretFile struct {
	Name  string
	Value []byte `json:"-"`
}

// SecretFilesMountDir is where secret files appear inside a container.
const SecretFilesMountDir = "/run/secrets"

// EnvSecretFilesDir overrides the host directory secret files are staged in.
// It must be memory backed and visible to the Docker daemon at the same path.
const EnvSecretFilesDir = "APP_SECRET_FILES_DIR" //nolint:gosec // env var name, not a credential

const secretDirLabel = hostReservedLabelPrefix + "secret-dir"

// "~" cannot appear in a container name, so one name's prefix never matches another's.
const secretDirSep = "~"

// ErrSecretFilesUnavailable means this host cannot deliver secrets as files.
var ErrSecretFilesUnavailable = errors.New("docker: secret files unavailable")

// errSecretFilesHost is the documented reason a host that is not Linux cannot deliver files.
var errSecretFilesHost = errors.New("file delivery of secrets needs a Linux host")

// ErrSecretFilesMissing means a container's secret files are gone (host
// reboot), so it has to be created again.
var ErrSecretFilesMissing = errors.New("docker: the container's secret files no longer exist (host reboot), it has to be created again: redeploy the app")

var secretFileName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// memoryBacked is a variable so tests can stage files outside a real tmpfs.
var memoryBacked = isMemoryBacked

var defaultSecretFilesDir = sync.OnceValue(brandSecretFilesDir)

// brandSecretFilesDir must match the root internal/bindmount forbids; a test pins both to the brand.
func brandSecretFilesDir() string {
	return "/var/lib/" + strings.ToLower(cmp.Or(os.Getenv("APP_BRAND_SHORT_NAME"), "levelrail")) + "-secrets"
}

// SecretFilesDir is the host directory secret files are staged in.
func SecretFilesDir() string {
	// ref: 6138dc5dae2f
	if d := strings.TrimSpace(os.Getenv(EnvSecretFilesDir)); d != "" {
		return filepath.Clean(d)
	}
	return defaultSecretFilesDir()
}

// ValidSecretFileName reports whether a variable name is usable as a file name.
func ValidSecretFileName(name string) bool { return secretFileName.MatchString(name) }

// CheckSecretFilesHost reports why this host cannot deliver secret files, or nil when it can try.
func CheckSecretFilesHost() error {
	if _, err := memoryBacked("/"); errors.Is(err, errSecretFilesHost) {
		return fmt.Errorf("%w: %w", ErrSecretFilesUnavailable, err)
	}
	return prepareSecretFilesRoot(SecretFilesDir())
}

// prepareSecretFilesRoot creates the staging directory and refuses one that would put secrets on disk.
func prepareSecretFilesRoot(root string) error {
	if !filepath.IsAbs(root) {
		return fmt.Errorf("%w: %s must be an absolute path", ErrSecretFilesUnavailable, root)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		// The host is the real reason when it can never work, not the directory.
		if _, host := memoryBacked(root); errors.Is(host, errSecretFilesHost) {
			return fmt.Errorf("%w: %w", ErrSecretFilesUnavailable, host)
		}
		return fmt.Errorf("%w: create %s: %w", ErrSecretFilesUnavailable, root, err)
	}
	ok, err := memoryBacked(root)
	if err != nil {
		return fmt.Errorf("%w: check %s: %w", ErrSecretFilesUnavailable, root, err)
	}
	if !ok {
		return fmt.Errorf("%w: %s is not memory backed, mount a tmpfs there", ErrSecretFilesUnavailable, root)
	}
	return nil
}

// SecretFilePath is the in-container path of the named secret file.
func SecretFilePath(name string) string { return path.Join(SecretFilesMountDir, name) }

// stagedSecrets is one container's secret files on the host.
type stagedSecrets struct {
	dir     string
	sources []string
	mounts  []mount.Mount
}

func (c *Client) stageSecretFiles(ctx context.Context, spec ContainerSpec) (*stagedSecrets, error) {
	if spec.UsernsMode != "" {
		return nil, fmt.Errorf("%w: not supported with a user namespace mode", ErrSecretFilesUnavailable)
	}
	info, err := c.daemonInfo(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: read engine info: %w", ErrSecretFilesUnavailable, err)
	}
	for _, o := range info.SecurityOptions {
		if strings.Contains(o, "name=userns") || strings.Contains(o, "name=rootless") {
			return nil, fmt.Errorf("%w: not supported on a rootless or user namespace remapped engine", ErrSecretFilesUnavailable)
		}
	}
	return writeSecretFiles(SecretFilesDir(), spec.Name, spec.SecretFiles)
}

func writeSecretFiles(root, container string, files []SecretFile) (*stagedSecrets, error) {
	if container == "" || strings.ContainsAny(container, `/\`+secretDirSep) {
		return nil, fmt.Errorf("%w: container name %q", ErrSecretFilesUnavailable, container)
	}
	if err := prepareSecretFilesRoot(root); err != nil {
		return nil, err
	}
	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return nil, fmt.Errorf("docker: secret directory name: %w", err)
	}
	s := &stagedSecrets{dir: filepath.Join(root, container+secretDirSep+hex.EncodeToString(suffix))}
	if err := os.Mkdir(s.dir, 0o700); err != nil {
		return nil, fmt.Errorf("%w: create secret directory: %w", ErrSecretFilesUnavailable, err)
	}
	for _, f := range files {
		if !ValidSecretFileName(f.Name) {
			s.discard()
			return nil, fmt.Errorf("%w: %q cannot be a file name", ErrSecretFilesUnavailable, f.Name)
		}
		src := filepath.Join(s.dir, f.Name)
		if err := writeSecretFile(src, f.Value); err != nil {
			s.discard()
			return nil, fmt.Errorf("%w: write %s: %w", ErrSecretFilesUnavailable, f.Name, err)
		}
		s.sources = append(s.sources, src)
		// Mounted one by one so files an app already keeps in the directory stay visible.
		s.mounts = append(s.mounts, mount.Mount{Type: mount.TypeBind, Source: src, Target: SecretFilePath(f.Name), ReadOnly: true})
	}
	return s, nil
}

func writeSecretFile(name string, value []byte) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o400) //nolint:gosec // name is a validated file name inside our own directory
	if err != nil {
		return err
	}
	_, werr := f.Write(value)
	return errors.Join(werr, f.Close())
}

func (s *stagedSecrets) discard() {
	if s == nil {
		return
	}
	if err := os.RemoveAll(s.dir); err != nil {
		slog.Warn("docker: could not delete a secret directory", slog.String("dir", s.dir), slog.String("error", err.Error()))
	}
}

// ownSecretFiles gives the files to the user the container runs as, so a 0400
// file is readable by the app and nobody else but root.
func (c *Client) ownSecretFiles(ctx context.Context, containerID string, spec ContainerSpec, s *stagedSecrets) error {
	user := spec.User
	if user == "" {
		inspect, err := c.inspectImage(ctx, spec.Image)
		if err != nil {
			return fmt.Errorf("%w: inspect image: %w", ErrSecretFilesUnavailable, err)
		}
		if inspect.Config != nil {
			user = inspect.Config.User
		}
	}
	uid, gid := 0, 0
	if !isRootUser(user) {
		var err error
		if uid, gid, err = c.resolveImageUser(ctx, containerID, user); err != nil {
			return fmt.Errorf("%w: %w", ErrSecretFilesUnavailable, err)
		}
	}
	for _, src := range s.sources {
		if err := os.Chown(src, uid, gid); err != nil {
			return fmt.Errorf("%w: hand a file to the app user: %w", ErrSecretFilesUnavailable, err)
		}
	}
	return nil
}

// ownedSecretDir rejects a label that does not name a directory staged for
// container, since image labels are not ours to trust.
func ownedSecretDir(root, container, dir string) bool {
	return dir != "" && container != "" && filepath.Clean(dir) == dir &&
		filepath.Dir(dir) == root && strings.HasPrefix(filepath.Base(dir), container+secretDirSep)
}

// secretDirOf returns the secret directory of a container, or "".
func (c *Client) secretDirOf(ctx context.Context, id string) string {
	// The root is not required to exist: a reboot can take it along with the files.
	root := SecretFilesDir()
	resp, err := c.containerInspect(ctx, id)
	if err != nil || resp.Config == nil {
		return ""
	}
	dir := resp.Config.Labels[secretDirLabel]
	if !ownedSecretDir(root, strings.TrimPrefix(resp.Name, "/"), dir) {
		return ""
	}
	return dir
}

func dropSecretDir(dir string) {
	if dir != "" {
		(&stagedSecrets{dir: dir}).discard()
	}
}

// sweepSecretDirs deletes directories left by earlier containers of this name.
func sweepSecretDirs(root, container, keep string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, filepath.Join(root, e.Name()))
	}
	for _, dir := range slices.DeleteFunc(names, func(d string) bool { return d == keep || !ownedSecretDir(root, container, d) }) {
		dropSecretDir(dir)
	}
}
