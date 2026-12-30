package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/version"
	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/limadist"
	"github.com/glincker/levelrail/internal/vmruntime/mirror"
)

// vmControlPlaneDir keeps a fetched binary so a cut off setup can resume with it.
const vmControlPlaneDir = "control-plane"

// releaseTag is the release this CLI was built from; a development build has none.
func releaseTag() (string, bool) {
	// ref: fe24e27b1f45
	v := version.Version
	if v != "" && v[0] >= '0' && v[0] <= '9' {
		v = "v" + v
	}
	if !strings.HasPrefix(v, "v") || !selfupgrade.ValidTag(v) {
		return "", false
	}
	return v, true
}

// guestArchSuffix maps the Lima arch name to the release asset suffix.
func guestArchSuffix(arch string) (string, error) {
	switch arch {
	case "aarch64":
		return "arm64", nil
	case "x86_64":
		return "amd64", nil
	}
	return "", fmt.Errorf("no control plane release for guest arch %q", arch)
}

// tagIdentity accepts only the release workflow run for this exact tag.
func tagIdentity(repo, tag string) string {
	return strings.TrimSuffix(selfupgrade.ReleaseIdentityRegexp(repo), "v.*") + regexp.QuoteMeta(tag) + "$"
}

// fetchControlPlane downloads the control plane release tag, or this CLI's own when tag is empty,
// and returns it only after the signature and checksum pass. The caller runs cleanup when done.
func (e *vmEnv) fetchControlPlane(ctx context.Context, tag string, lookupEnv vmruntime.Lookup, stdout io.Writer) (path string, cleanup func(), err error) {
	if tag == "" {
		own, ok := releaseTag()
		if !ok {
			return "", nil, errors.New("--control-plane-bin PATH is required (a linux build)")
		}
		tag = own
	}
	suffix, err := guestArchSuffix(e.arch)
	if err != nil {
		return "", nil, err
	}
	src, err := updateSource(lookupEnv)
	if err != nil {
		return "", nil, err
	}
	b, err := brand.LoadEmbedded()
	if err != nil {
		return "", nil, fmt.Errorf("load release settings: %w", err)
	}
	asset := b.BinaryName + "-linux-" + suffix
	if err := os.MkdirAll(e.dataDir, 0o700); err != nil {
		return "", nil, err
	}
	work, err := os.MkdirTemp(e.dataDir, "fetch-*")
	if err != nil {
		return "", nil, fmt.Errorf("create download directory: %w", err)
	}
	cleanup = func() { _ = os.RemoveAll(work) }
	defer func() {
		if err != nil {
			cleanup()
			path, cleanup = "", nil
			err = fmt.Errorf("fetch the control plane %s (or pass --control-plane-bin PATH): %w", tag, err)
		}
	}()
	_, _ = fmt.Fprintf(stdout, "Downloading the control plane %s (%s)...\n", tag, asset)
	configured, _ := lookupEnv(mirror.Env)
	bases, err := mirror.Candidates(configured, src.DownloadBase)
	if err != nil {
		return "", cleanup, err
	}
	verify := e.verifyRelease
	if verify == nil {
		// Pinned to this tag: the binary cannot run on this host to prove its version.
		verify = selfupgrade.Signer{
			Mode:           selfupgrade.VerifyRequire,
			IdentityRegexp: tagIdentity(src.Repo, tag),
			Issuer:         selfupgrade.CosignOIDCIssuer,
			TUFCacheDir:    filepath.Join(e.dataDir, tufCacheDirName),
		}.Verify
	}
	// Each source is fetched and verified on its own, the mirror first, so a bad mirror never
	// hides a good original. Nothing unverified is ever returned.
	try := func(base string, n int) (string, string, error) {
		dir := filepath.Join(work, strconv.Itoa(n))
		if err := os.Mkdir(dir, 0o700); err != nil {
			return "", "", err
		}
		fetcher := selfupgrade.Fetcher{BaseURL: base, Client: src.Client,
			AllowHTTP: src.AllowHTTP || strings.HasPrefix(base, "http://")}
		got, err := fetcher.Fetch(ctx, tag, asset, dir)
		if err != nil {
			return "", "", err
		}
		// A sign-in page saved as the file fails verification; say that instead.
		explain := func(cause error) error {
			host := base
			if u, perr := url.Parse(base); perr == nil && u.Host != "" {
				host = u.Host
			}
			if page := limadist.CheckWebPage(got.BinaryPath, host); errors.Is(page, limadist.ErrWebPage) {
				return page
			}
			return cause
		}
		detail, err := verify(ctx, got.ChecksumsPath, got.BundlePath)
		if err != nil {
			return "", "", explain(err)
		}
		if err := selfupgrade.VerifyChecksum(got.BinaryPath, got.ChecksumsPath, asset); err != nil {
			return "", "", explain(err)
		}
		return got.BinaryPath, detail, nil
	}
	var binary, detail string
	var failures []error
	for n, base := range bases {
		if binary, detail, err = try(base, n); err == nil {
			break
		}
		failures = append(failures, err)
		if ctx.Err() != nil {
			break
		}
	}
	if err != nil {
		return "", cleanup, errors.Join(failures...)
	}
	_, _ = fmt.Fprintf(stdout, "Verified: %s\n", detail)
	return binary, cleanup, nil
}

// keepControlPlane fetches into a stable path that outlives this run.
func (e *vmEnv) keepControlPlane(ctx context.Context, lookupEnv vmruntime.Lookup, stdout io.Writer) (string, error) {
	got, cleanup, err := e.fetchControlPlane(ctx, "", lookupEnv, stdout)
	if err != nil {
		return "", err
	}
	defer cleanup()
	dir := filepath.Join(e.dataDir, vmControlPlaneDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	dest := filepath.Join(dir, filepath.Base(got))
	if err := os.Rename(got, dest); err != nil {
		return "", fmt.Errorf("keep the control plane binary: %w", err)
	}
	return dest, nil
}

// fetchForFreshGuest downloads only when the guest definitely has no control plane, or setup never
// finished and it cannot be checked. A dev build returns "" so installBinary keeps its own message.
func (e *vmEnv) fetchForFreshGuest(ctx context.Context, setup bool, lookupEnv vmruntime.Lookup, stdout io.Writer) (string, func(), error) {
	none := func() {}
	if _, ok := releaseTag(); !ok {
		return "", none, nil
	}
	have, err := e.guestTest(ctx, "-x", vmGuestBin)
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return "", none, ctx.Err()
	case err != nil && !setup:
		// An unreadable check must never overwrite a working binary.
		return "", none, err
	case err == nil && have:
		return "", none, nil
	}
	return e.fetchControlPlane(ctx, "", lookupEnv, stdout)
}

// dropKept removes the kept binary once the guest has it; other paths are left alone.
func (e *vmEnv) dropKept(bin string) {
	if filepath.Dir(bin) != filepath.Join(e.dataDir, vmControlPlaneDir) {
		return
	}
	if err := os.Remove(bin); err == nil || errors.Is(err, fs.ErrNotExist) { //nolint:gosec // G703: confined to the control plane dir checked above
		_ = os.Remove(filepath.Dir(bin)) //nolint:gosec // G703: same checked directory
	}
}
