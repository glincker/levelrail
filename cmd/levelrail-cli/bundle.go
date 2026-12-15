package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/glincker/levelrail"
	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/bundle"
	"github.com/glincker/levelrail/internal/diskfree"
	"github.com/glincker/levelrail/internal/selfupgrade"
)

const bundleUsageText = `Usage:
  %[1]s bundle create --version X --arch amd64,arm64 --templates a,b,c --out file.tar [--push-to REGISTRY]
  %[1]s bundle verify file.tar [--bundle-sha256 HEX] [--sigstore-trusted-root FILE] [--host]
  %[1]s bundle apply file.tar [--bundle-sha256 HEX] [--sigstore-trusted-root FILE]
  %[1]s bundle push file.tar --to REGISTRY [--arch amd64] [--bundle-sha256 HEX]

An offline install bundle holds the release binaries, signed checksums,
install.sh and the container images, all pinned by digest.

  create   run on a connected machine (needs docker). Pulls every image by
           digest for each --arch and refuses an image it cannot pin
  verify   check a bundle without installing it, no network (--host also checks architecture and free disk)
  apply    verify a bundle and upgrade this host from it, no network (root)
  push     load the images and push them to a private registry, then print
           the registry.mirror_prefix value to set

A bundle must be signed. Without a verifiable signature (or on a host without
cosign) it is refused unless --bundle-sha256 (env LEVELRAIL_BUNDLE_SHA256)
equals the sha256 printed by bundle create, taken over a separate channel. A
host that already verified a signed release refuses an unsigned bundle always.

Offline signature checks need a Sigstore trusted root, because the default
trust refresh reaches the network. Pass --sigstore-trusted-root FILE (env
LEVELRAIL_SIGSTORE_TRUSTED_ROOT). bundle create writes the creator's root next
to the tar as bundle.sigstore-root.json and prints its sha256; carry it over a
trusted channel, never trust a root taken from the bundle itself.

Install on a new offline host with: sudo sh install.sh --bundle file.tar [--bundle-sha256 HEX]
Caps: LEVELRAIL_BUNDLE_MAX_BYTES, LEVELRAIL_BUNDLE_MAX_FILE_BYTES, LEVELRAIL_BUNDLE_MAX_FILES.
`

func runBundle(prog string, args []string, stdout, stderr io.Writer, lookup func(string) (string, bool)) int {
	// ref: b9aea5b04c7e
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprintf(stdout, bundleUsageText, prog)
		return exitOK
	}
	getenv := func(k string) string { v, _ := lookup(k); return v }
	ctx := context.Background()
	err := func() error {
		switch args[0] {
		case "create":
			return bundleCreate(ctx, prog, args[1:], stdout, stderr, getenv)
		case "verify", "apply", "push":
			return bundleOpenCmd(ctx, args[0], prog, args[1:], stdout, stderr, getenv)
		}
		return fmt.Errorf("unknown bundle command %q (see %s bundle --help)", args[0], prog)
	}()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "error:", err)
		return exitUsage
	}
	return exitOK
}

// bundleSigner builds the verifier. open is true when a bundle is being
// installed or checked, where the host's signature pin must apply.
func bundleSigner(getenv func(string) string, open bool, rootFlag string) selfupgrade.Signer {
	mode := getenv("APP_INSTALL_VERIFY")
	if mode == "" {
		mode = selfupgrade.VerifyAuto
	}
	repo := ""
	if b, err := brand.LoadEmbedded(); err == nil {
		repo = b.RepoSlug()
	}
	sg := selfupgrade.Signer{Mode: mode, IdentityRegexp: selfupgrade.ReleaseIdentityRegexp(repo), Issuer: selfupgrade.CosignOIDCIssuer}
	if open {
		dataDir := getenv("LEVELRAIL_DATA_DIR")
		if dataDir == "" {
			dataDir = getenv("APP_DATA_DIR")
		}
		if dataDir == "" {
			dataDir = defaultBundleDataDir
		}
		// An unreadable pin counts as pinned, the safe side.
		_, pinned, err := selfupgrade.ReadPin(dataDir)
		sg.Pinned = pinned || err != nil
		sg.TUFCacheDir = selfupgrade.TUFCacheDir(dataDir)
		explicit := rootFlag
		if explicit == "" {
			explicit = getenv(selfupgrade.EnvTrustedRoot)
		}
		home, _ := os.UserHomeDir()
		sg.TrustedRootPath = selfupgrade.ResolveTrustedRoot(explicit, home, sg.TUFCacheDir)
	}
	return sg
}

// defaultBundleDataDir matches the installer's LEVELRAIL_DATA_DIR default.
const defaultBundleDataDir = "/var/lib/levelrail-data"

func bundleCreate(ctx context.Context, prog string, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet(prog+" bundle create", flag.ContinueOnError)
	fs.SetOutput(stderr)
	version := fs.String("version", "", "release version, for example 1.7.5")
	arch := fs.String("arch", runtime.GOARCH, "comma separated: amd64, arm64")
	templates := fs.String("templates", "", "comma separated template ids to include")
	out := fs.String("out", "", "bundle file to write")
	pushTo := fs.String("push-to", "", "also push the images to this private registry")
	if err := fs.Parse(args); err != nil {
		return err
	}
	b, err := brand.LoadEmbedded()
	if err != nil {
		return err
	}
	base := getenv("LEVELRAIL_RELEASE_BASE_URL")
	if base == "" {
		base = "https://github.com/" + b.RepoSlug() + "/releases/download"
	}
	archs := splitCSV(*arch)
	if *pushTo != "" && len(archs) != 1 {
		return fmt.Errorf("--push-to serves one architecture per registry, pick one --arch")
	}
	m, err := bundle.Create(ctx, bundle.Options{
		AgentName: b.AgentName(),
		Version:   *version, Arch: archs, Templates: splitCSV(*templates), Out: *out,
		Fetcher: selfupgrade.Fetcher{BaseURL: base}, Signer: bundleSigner(getenv, false, ""), Run: bundle.ExecDocker, Progress: stderr,
	})
	if err != nil {
		return err
	}
	sum, _ := bundle.HashFile(*out)
	_, _ = fmt.Fprintf(stdout, "wrote %s: %s, %d images, %d files\nbundle sha256: %s\nCompare this value on the offline host over a separate channel, and pass it as --bundle-sha256 when the bundle is not signed or cosign is missing.\n", *out, m.Version, len(m.Images), len(m.Files), sum)
	exportTrustedRoot(*out, stdout)
	if *pushTo != "" {
		return bundlePushFile(ctx, *out, archs[0], *pushTo, sum, "", stdout, getenv)
	}
	return nil
}

func bundleOpenCmd(ctx context.Context, verb, prog string, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet(prog+" bundle "+verb, flag.ContinueOnError)
	fs.SetOutput(stderr)
	to := fs.String("to", "", "push: registry host with an optional path")
	arch := fs.String("arch", runtime.GOARCH, "push: architecture to push")
	rootFlag := fs.String("sigstore-trusted-root", "", "trusted_root.json for offline signature checks (env "+selfupgrade.EnvTrustedRoot+")")
	hostCheckFlag := fs.Bool("host", false, "verify: also check architecture and free disk space on this host")
	pin := fs.String("bundle-sha256", getenv("LEVELRAIL_BUNDLE_SHA256"), "sha256 of the whole tar, from the bundle create output")
	// The file may come before the flags.
	var file string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		file, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if file == "" && fs.NArg() == 1 {
		file = fs.Arg(0)
	}
	if file == "" {
		return fmt.Errorf("%s bundle %s needs the bundle file", prog, verb)
	}
	switch verb {
	case "push":
		return bundlePushFile(ctx, file, *arch, *to, *pin, *rootFlag, stdout, getenv)
	case "apply":
		return bundleApply(ctx, file, *pin, *rootFlag, stdout, stderr, getenv)
	}
	o, err := bundle.Open(ctx, file, bundle.LimitsFromEnv(getenv), bundleSigner(getenv, true, *rootFlag), *pin)
	if err != nil {
		return err
	}
	defer o.Close()
	_, _ = fmt.Fprintf(stdout, "bundle ok: %s, %d images, %d files\nsignature: %s\n", o.M.Version, len(o.M.Images), len(o.M.Files), o.SignatureDetail)
	if *hostCheckFlag {
		info, derr := diskfree.Stat(filepath.Dir(file))
		if derr != nil {
			return fmt.Errorf("read free disk space: %w", derr)
		}
		return failedHostChecks(stdout, bundleHostChecks(o.M, bundleFileSize(file), info.Free, bundleDiskFactor(getenv), runtime.GOARCH))
	}
	return nil
}

func bundlePushFile(ctx context.Context, file, arch, registry, pin, rootFlag string, stdout io.Writer, getenv func(string) string) error {
	o, err := bundle.Open(ctx, file, bundle.LimitsFromEnv(getenv), bundleSigner(getenv, true, rootFlag), pin)
	if err != nil {
		return err
	}
	defer o.Close()
	prefix, err := bundle.Push(ctx, bundle.ExecDocker, o, arch, registry)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "pushed the %s images to %s\nSet registry.mirror_prefix to: %s\n", arch, prefix, prefix)
	return nil
}

// bundleApply copies the bundle once into a private temp file, verifies that
// copy and has the bundle's own install.sh upgrade from the same copy, so the
// bytes checked are the bytes installed. install.sh verifies again and reuses
// the installer upgrade path (backup, swap, health check, rollback).
func bundleApply(ctx context.Context, file, pin, rootFlag string, stdout, stderr io.Writer, getenv func(string) string) error {
	dir, err := os.MkdirTemp("", "bundle-apply-")
	if err != nil {
		return fmt.Errorf("create private copy directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	copyPath := filepath.Join(dir, "bundle.tar")
	if err := copyPrivate(file, copyPath); err != nil {
		return err
	}
	sg := bundleSigner(getenv, true, rootFlag)
	o, err := bundle.Open(ctx, copyPath, bundle.LimitsFromEnv(getenv), sg, pin)
	if err != nil {
		return err
	}
	defer o.Close()
	_, _ = fmt.Fprintf(stdout, "bundle ok: %s. signature: %s\n", o.M.Version, o.SignatureDetail)
	script, which, err := bundleInstaller(o.Dir, dir, levelrail.InstallScript, o.SignatureVerified || pin != "")
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "installer: %s\n", which)
	args := []string{script, "upgrade", "--bundle", copyPath}
	env := os.Environ()
	if sg.TrustedRootPath != "" {
		env = append(env, selfupgrade.EnvTrustedRoot+"="+sg.TrustedRootPath)
	}
	// The tar is already verified here and the sha256 ties the private copy to
	// it, so a host without cosign must not fail the second check in install.sh.
	if o.SignatureVerified {
		args = append(args, "--bundle-sha256", o.TarSHA256)
		env = append(env, "LEVELRAIL_BUNDLE_PREVERIFIED=1")
	} else if pin != "" {
		args = append(args, "--bundle-sha256", o.TarSHA256)
	}
	cmd := exec.CommandContext(ctx, "sh", args...) //nolint:gosec // script was just verified against the signed checksums
	cmd.Env = env
	cmd.Stdout, cmd.Stderr, cmd.Stdin = stdout, stderr, os.Stdin
	return cmd.Run()
}

// bundleInstaller returns the install.sh to run. The bundle's own script is
// used only when the bundle was authenticated (signature or sha256 pin) and it
// knows --bundle; otherwise the copy embedded in this CLI is written to the
// private directory.
func bundleInstaller(bundleDir, privDir string, embedded []byte, trusted bool) (path, which string, err error) {
	own := filepath.Join(bundleDir, bundle.InstallName)
	data, err := os.ReadFile(own) //nolint:gosec // verified against the signed checksums by bundle.Open
	if err != nil {
		return "", "", fmt.Errorf("read bundle installer: %w", err)
	}
	if trusted && bytes.Contains(data, []byte("--bundle=*")) {
		return own, "the bundle's own install.sh (verified)", nil
	}
	fallback := filepath.Join(privDir, "cli-install.sh")
	if err := os.WriteFile(fallback, embedded, 0o700); err != nil { //nolint:gosec // private temp dir, run by sh
		return "", "", fmt.Errorf("write embedded installer: %w", err)
	}
	return fallback, "the install.sh embedded in this CLI (the bundle's install.sh predates --bundle)", nil
}

func copyPrivate(src, dst string) error {
	in, err := os.Open(src) //nolint:gosec // operator named this bundle
	if err != nil {
		return fmt.Errorf("open bundle: %w", err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // fresh path in a private directory
	if err != nil {
		return fmt.Errorf("copy bundle: %w", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return fmt.Errorf("copy bundle: %w", err)
	}
	return out.Close()
}

// exportTrustedRoot copies the creator's cached trusted root next to the tar so
// the operator can carry it separately. It is trust material, never put inside
// the bundle, and the operator must pin its sha256 over a trusted channel.
func exportTrustedRoot(out string, stdout io.Writer) {
	home, _ := os.UserHomeDir()
	for _, p := range selfupgrade.TrustedRootCandidates(home, "") {
		data, err := os.ReadFile(p) //nolint:gosec // the creator's own Sigstore cache
		if err != nil {
			continue
		}
		dst := filepath.Join(filepath.Dir(out), "bundle.sigstore-root.json")
		if err := os.WriteFile(dst, data, 0o644); err != nil { //nolint:gosec // public trust metadata
			return
		}
		sum := sha256.Sum256(data)
		_, _ = fmt.Fprintf(stdout, "wrote %s (sigstore trusted root)\ntrusted root sha256: %s\nThis is trust material: carry it to the offline host over a trusted channel, compare the sha256 there, and pass it as --sigstore-trusted-root. Never take it from the bundle.\n", dst, hex.EncodeToString(sum[:]))
		return
	}
	_, _ = fmt.Fprintln(stdout, "no cached Sigstore trusted root found to export; copy trusted_root.json from a machine that ran cosign")
}
