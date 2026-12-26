package cliupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/selfupgrade"
)

// Actions reported in Result.Action.
const (
	ActionUpToDate   = "up-to-date"
	ActionWouldApply = "would-update"
	ActionUpdated    = "updated"
)

const smokeTimeout = 10 * time.Second

// ErrNotWritable means the executable's directory cannot take a staged file.
var ErrNotWritable = errors.New("cannot write next to the running executable")

// ErrManagedPath means a package manager owns the executable.
var ErrManagedPath = errors.New("the running executable is managed by a package manager")

// Options configures one update run.
type Options struct {
	Source Source
	// Current is the running version, Target an explicit tag ("" means latest).
	Current string
	Target  string
	DryRun  bool
	// Force skips the package-manager path refusal.
	Force bool
	// ExePath is the resolved path of the running executable.
	ExePath string
	// TUFCacheDir keeps Sigstore trust metadata between runs.
	TUFCacheDir string
	// Confirm runs after the plan is known and before any download; an error aborts.
	Confirm func(current, target string) error
	// Verify checks the signature over checksums.txt. Nil verifies in process,
	// in require mode, so a release without a valid signature is never applied.
	Verify func(ctx context.Context, checksumsPath, bundlePath string) (string, error)
}

// Result describes what a run did or would do.
type Result struct {
	Action       string `json:"action"`
	Current      string `json:"current"`
	Target       string `json:"target"`
	Asset        string `json:"asset"`
	Path         string `json:"path"`
	Verification string `json:"verification,omitempty"`
	Backup       string `json:"backup,omitempty"`
	// Alias is the refreshed lrail link or copy, empty when there is none.
	Alias string `json:"alias,omitempty"`
}

// ExecutablePath returns the running binary with symlinks resolved, so the
// swap replaces the real file and never a link.
func ExecutablePath() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate running executable: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("resolve running executable: %w", err)
	}
	return resolved, nil
}

// Update replaces o.ExePath with the target release after verifying it. On
// any error before the final rename the current binary is untouched.
func Update(ctx context.Context, o Options) (Result, error) {
	res := Result{Current: o.Current, Asset: o.Source.Asset, Path: o.ExePath}
	if runtime.GOOS == "windows" {
		return res, errors.New("in-place update is not supported on Windows, re-run install-cli.ps1")
	}
	target := o.Target
	if target == "" {
		latest, err := o.Source.Latest(ctx)
		if err != nil {
			return res, err
		}
		if latest == "" {
			return res, fmt.Errorf("no release ships %s", o.Source.Asset)
		}
		if o.Current != "dev" && !Newer(o.Current, latest) {
			res.Target, res.Action = o.Current, ActionUpToDate
			return res, nil
		}
		if o.Current == "dev" {
			return res, errors.New("this is a development build, so there is nothing to compare against: pass --version <tag> to choose a release")
		}
		target = latest
	} else if !selfupgrade.ValidTag(target) {
		return res, fmt.Errorf("refusing unsafe release tag %q", target)
	}
	res.Target = target
	if target == o.Current {
		res.Action = ActionUpToDate
		return res, nil
	}
	if hint := ManagedPathHint(o.ExePath); hint != "" && !o.Force {
		return res, fmt.Errorf("%w: %s. Pass --force to replace it anyway", ErrManagedPath, hint)
	}
	if o.DryRun {
		res.Action = ActionWouldApply
		return res, nil
	}
	if o.Confirm != nil {
		if err := o.Confirm(o.Current, target); err != nil {
			return res, err
		}
	}
	detail, backup, err := apply(ctx, o, target)
	res.Verification, res.Backup = detail, backup
	if err != nil {
		return res, err
	}
	prior, _ := hashFile(res.Backup)
	res.Alias = RefreshAlias(o.ExePath, prior)
	res.Action = ActionUpdated
	return res, nil
}

func apply(ctx context.Context, o Options, target string) (detail, backup string, err error) {
	stage, err := stageFile(o.ExePath)
	if err != nil {
		return "", "", err
	}
	renamed := false
	defer func() {
		if !renamed {
			_ = os.Remove(stage)
		}
	}()

	work, err := os.MkdirTemp("", "cli-update-")
	if err != nil {
		return "", "", fmt.Errorf("create download directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(work) }()

	fetched, err := selfupgrade.Fetcher{BaseURL: o.Source.DownloadBase, Client: o.Source.Client, AllowHTTP: o.Source.AllowHTTP}.
		Fetch(ctx, target, o.Source.Asset, work)
	if err != nil {
		return "", "", err
	}
	verify := o.Verify
	if verify == nil {
		verify = selfupgrade.Signer{
			Mode:           selfupgrade.VerifyRequire,
			IdentityRegexp: selfupgrade.ReleaseIdentityRegexp(o.Source.Repo),
			Issuer:         selfupgrade.CosignOIDCIssuer,
			TUFCacheDir:    o.TUFCacheDir,
		}.Verify
	}
	detail, err = verify(ctx, fetched.ChecksumsPath, fetched.BundlePath)
	if err != nil {
		return "", "", err
	}
	if err := copyInto(stage, fetched.BinaryPath); err != nil {
		return detail, "", err
	}
	// Hash the staged copy, not the download, so the bytes that get renamed are the bytes checked.
	if err := selfupgrade.VerifyChecksum(stage, fetched.ChecksumsPath, o.Source.Asset); err != nil {
		return detail, "", err
	}
	if err := smoke(ctx, stage, target, "downloaded binary"); err != nil {
		return detail, "", err
	}
	backup = BackupPath(o.ExePath)
	if err := keepBackup(o.ExePath, backup); err != nil {
		return detail, "", fmt.Errorf("keep a backup of the current binary: %w", err)
	}
	if err := os.Rename(stage, o.ExePath); err != nil {
		return detail, "", fmt.Errorf("replace %s: %w", o.ExePath, err)
	}
	renamed = true
	return detail, backup, nil
}

// stageFile creates the temp file beside the executable, which doubles as the
// writability probe and keeps the final rename on one filesystem.
func stageFile(exe string) (string, error) {
	mode := fs.FileMode(0o755)
	if st, err := os.Stat(exe); err == nil {
		mode = st.Mode().Perm() | 0o111
	}
	f, err := os.CreateTemp(filepath.Dir(exe), "."+filepath.Base(exe)+".update-*")
	if err != nil {
		return "", fmt.Errorf("%w (%s): %w. Re-run with sudo (sudo levelrail-cli update --yes), or reinstall somewhere you own: curl -fsSL https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh | LEVELRAIL_CLI_INSTALL_DIR=$HOME/.local/bin sh", ErrNotWritable, filepath.Dir(exe), err)
	}
	name := f.Name()
	if err := f.Chmod(mode); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return "", fmt.Errorf("set permissions on staged file: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return "", fmt.Errorf("close staged file: %w", err)
	}
	return name, nil
}

func copyInto(dst, src string, mode ...fs.FileMode) error {
	in, err := os.Open(src) //nolint:gosec // src is inside the update's own temp directory
	if err != nil {
		return fmt.Errorf("open download: %w", err)
	}
	defer func() { _ = in.Close() }()
	flags, perm := os.O_WRONLY|os.O_TRUNC, fs.FileMode(0)
	if len(mode) > 0 {
		flags, perm = os.O_WRONLY|os.O_TRUNC|os.O_CREATE, mode[0]
	}
	out, err := os.OpenFile(dst, flags, perm) //nolint:gosec // dst is the update's own staged or backup file
	if err != nil {
		return fmt.Errorf("open staged file: %w", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return fmt.Errorf("write staged file: %w", err)
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return fmt.Errorf("sync staged file: %w", err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("close staged file: %w", err)
	}
	return nil
}

// smoke runs the verified binary once to confirm it starts and reports the
// requested version. Fixed argv, no shell, a timeout and a scrubbed environment.
func smoke(ctx context.Context, path, want, noun string) error {
	got, err := smokeVersion(ctx, path, noun)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("%w: wanted %s, got %s", selfupgrade.ErrVersionMismatch, want, got)
	}
	return nil
}

// smokeVersion runs path once and returns the version it reports; noun names the file in errors.
func smokeVersion(ctx context.Context, path, noun string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, smokeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "version", "--json") //nolint:gosec // path is our own staged, vetted binary
	cmd.Env = []string{"LEVELRAIL_CI=1"}
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("the %s did not run: %w", noun, err)
	}
	var report struct {
		CLI struct {
			Version string `json:"version"`
		} `json:"cli"`
	}
	if err := json.Unmarshal(out, &report); err != nil {
		return "", fmt.Errorf("the %s printed an unreadable version: %w", noun, err)
	}
	return report.CLI.Version, nil
}

// keepBackup copies exe to a temp file in the same directory and renames it over backup, so a
// planted symlink at backup is replaced rather than written through.
func keepBackup(exe, backup string) error {
	f, err := os.CreateTemp(filepath.Dir(exe), "."+filepath.Base(exe)+".bak-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_ = f.Close()
	if err := copyInto(tmp, exe); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o755); err != nil { //nolint:gosec // an executable backup must keep its exec bit
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, backup); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ManagedPathHint returns the right update command when path sits under a
// package manager's tree, or "" when the CLI is self-managed.
func ManagedPathHint(path string) string {
	p := filepath.ToSlash(path)
	switch {
	case inAppBundle(p):
		return "part of the Levelrail app, install the newest app instead"
	case strings.Contains(p, "/Cellar/levelrail-cli/"):
		return "installed from the old Homebrew tap formula, switch to homebrew-core with: brew uninstall levelrail-cli && brew install levelrail"
	case strings.Contains(p, "/Cellar/") || strings.HasPrefix(p, "/opt/homebrew/") || strings.HasPrefix(p, "/home/linuxbrew/"):
		return "installed by Homebrew, run: brew upgrade levelrail"
	case strings.HasPrefix(p, "/nix/store/"):
		return "installed by Nix, update it through your Nix configuration"
	case strings.HasPrefix(p, "/usr/bin/") || strings.HasPrefix(p, "/bin/"):
		return "installed by the system package manager, update it with apt, dnf or apk"
	}
	return ""
}
