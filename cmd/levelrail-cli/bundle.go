package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/bundle"
	"github.com/glincker/levelrail/internal/selfupgrade"
)

const bundleUsageText = `Usage:
  %[1]s bundle create --version X --arch amd64,arm64 --templates a,b,c --out file.tar [--push-to REGISTRY]
  %[1]s bundle verify file.tar
  %[1]s bundle apply file.tar
  %[1]s bundle push file.tar --to REGISTRY [--arch amd64]

An offline install bundle holds the release binaries, signed checksums,
install.sh and the container images, all pinned by digest.

  create   run on a connected machine (needs docker). Pulls every image by
           digest for each --arch and refuses an image it cannot pin
  verify   check a bundle without installing it, no network
  apply    verify a bundle and upgrade this host from it, no network (root)
  push     load the images and push them to a private registry, then print
           the registry.mirror_prefix value to set

Install on a new offline host with: sudo sh install.sh --bundle file.tar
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

func bundleSigner(getenv func(string) string) selfupgrade.Signer {
	mode := getenv("APP_INSTALL_VERIFY")
	if mode == "" {
		mode = selfupgrade.VerifyAuto
	}
	repo := ""
	if b, err := brand.LoadEmbedded(); err == nil {
		repo = b.RepoSlug()
	}
	return selfupgrade.Signer{Mode: mode, IdentityRegexp: selfupgrade.ReleaseIdentityRegexp(repo), Issuer: selfupgrade.CosignOIDCIssuer}
}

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
		Version: *version, Arch: archs, Templates: splitCSV(*templates), Out: *out,
		Fetcher: selfupgrade.Fetcher{BaseURL: base}, Signer: bundleSigner(getenv), Run: bundle.ExecDocker, Progress: stderr,
	})
	if err != nil {
		return err
	}
	sum, _ := bundle.HashFile(*out)
	_, _ = fmt.Fprintf(stdout, "wrote %s: %s, %d images, %d files\nsha256 %s\nCompare this digest on the offline host before installing.\n", *out, m.Version, len(m.Images), len(m.Files), sum)
	if *pushTo != "" {
		return bundlePushFile(ctx, *out, archs[0], *pushTo, stdout, getenv)
	}
	return nil
}

func bundleOpenCmd(ctx context.Context, verb, prog string, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet(prog+" bundle "+verb, flag.ContinueOnError)
	fs.SetOutput(stderr)
	to := fs.String("to", "", "push: registry host with an optional path")
	arch := fs.String("arch", runtime.GOARCH, "push: architecture to push")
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
		return bundlePushFile(ctx, file, *arch, *to, stdout, getenv)
	case "apply":
		return bundleApply(ctx, file, stdout, stderr, getenv)
	}
	o, err := bundle.Open(ctx, file, bundle.LimitsFromEnv(getenv), bundleSigner(getenv))
	if err != nil {
		return err
	}
	defer o.Close()
	_, _ = fmt.Fprintf(stdout, "bundle ok: %s, %d images, %d files\nsignature: %s\n", o.M.Version, len(o.M.Images), len(o.M.Files), o.SignatureDetail)
	return nil
}

func bundlePushFile(ctx context.Context, file, arch, registry string, stdout io.Writer, getenv func(string) string) error {
	o, err := bundle.Open(ctx, file, bundle.LimitsFromEnv(getenv), bundleSigner(getenv))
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

// bundleApply verifies here for a fast, plain error, then hands the upgrade to
// the bundle's own install.sh, which verifies again and reuses the installer
// upgrade path (backup, swap, health check, rollback) with no network.
func bundleApply(ctx context.Context, file string, stdout, stderr io.Writer, getenv func(string) string) error {
	o, err := bundle.Open(ctx, file, bundle.LimitsFromEnv(getenv), bundleSigner(getenv))
	if err != nil {
		return err
	}
	defer o.Close()
	_, _ = fmt.Fprintf(stdout, "bundle ok: %s. signature: %s\n", o.M.Version, o.SignatureDetail)
	cmd := exec.CommandContext(ctx, "sh", o.Dir+"/"+bundle.InstallName, "upgrade", "--bundle", file) //nolint:gosec // script was just verified against the signed checksums
	cmd.Stdout, cmd.Stderr, cmd.Stdin = stdout, stderr, os.Stdin
	return cmd.Run()
}
