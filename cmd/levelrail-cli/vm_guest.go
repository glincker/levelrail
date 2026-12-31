package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
)

const (
	envVMGuestStepTimeout = "APP_VM_GUEST_STEP_TIMEOUT"
	// Long enough to copy a large data directory inside the guest.
	defaultVMGuestStepTimeout = 15 * time.Minute
	// An old server may not know --version and start serving instead.
	vmGuestVersionSeconds = "20"
	// Holds a given binary only long enough to ask its version.
	vmGuestCandidate = "/tmp/levelrail-cp-check"
)

func guestStepTimeout(env vmruntime.Lookup) (time.Duration, error) {
	// ref: e3863c1f2276
	raw, ok := env(envVMGuestStepTimeout)
	if !ok || strings.TrimSpace(raw) == "" {
		return defaultVMGuestStepTimeout, nil
	}
	d, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s: %q is not a positive duration", envVMGuestStepTimeout, raw)
	}
	return d, nil
}

// guestTest runs `test op path` and keeps a definite no apart from a check that could not run.
func (e *vmEnv) guestTest(ctx context.Context, op, path string) (bool, error) {
	if e.stepTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.stepTimeout)
		defer cancel()
	}
	out, err := e.runner.Run(ctx, "shell", vmInstance, "--", "sudo", "sh", "-c", `if test "$1" "$2"; then echo yes; else echo no; fi`, "sh", op, path)
	if err == nil {
		switch strings.TrimSpace(string(out)) {
		case "yes":
			return true, nil
		case "no":
			return false, nil
		}
		err = errors.New("unexpected answer from the guest")
	}
	return false, fmt.Errorf("could not check %s in the guest: %w", path, err)
}

// guestVersion is what the installed control plane reports.
func (e *vmEnv) guestVersion(ctx context.Context) (string, error) {
	return e.versionAt(ctx, vmGuestBin)
}

func (e *vmEnv) versionAt(ctx context.Context, path string) (string, error) {
	out, err := e.runner.Run(ctx, "shell", vmInstance, "--", "timeout", vmGuestVersionSeconds, path, "--version")
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(out))
	if _, ok := parseSkewVersion(v); !ok {
		return "", fmt.Errorf("%q is not a release version", v)
	}
	return v, nil
}

// givenVersion asks a linux binary from this computer its version inside the guest, where it runs.
func (e *vmEnv) givenVersion(ctx context.Context, bin string) (string, error) {
	defer func() {
		_, _ = e.runner.Run(context.WithoutCancel(ctx), "shell", vmInstance, "--", "rm", "-f", vmGuestCandidate)
	}()
	for _, a := range [][]string{
		{"copy", bin, vmInstance + ":" + vmGuestCandidate},
		{"shell", vmInstance, "--", "chmod", "0755", vmGuestCandidate},
	} {
		if _, err := e.runner.Run(ctx, a...); err != nil {
			return "", err
		}
	}
	return e.versionAt(ctx, vmGuestCandidate)
}

// checkDowngrade refuses to install an older build than the running one, or when either version
// cannot be read. An empty bin means release tag is about to be fetched, or this CLI's when empty.
func (e *vmEnv) checkDowngrade(ctx context.Context, bin, tag string) error {
	if e.allowDowngrade {
		return nil
	}
	target, released := tag, tag != ""
	if !released {
		target, released = releaseTag()
	}
	if bin != "" {
		target = bin
	} else if !released {
		return nil
	}
	have, err := e.guestTest(ctx, "-x", vmGuestBin)
	if err != nil || !have {
		return err
	}
	current, err := e.guestVersion(ctx)
	if err != nil {
		return fmt.Errorf("could not read the version running in the VM, nothing was changed (pass --allow-downgrade to install %s anyway): %w", target, err)
	}
	if bin != "" {
		if target, err = e.givenVersion(ctx, bin); err != nil {
			return fmt.Errorf("could not read the version of %s, nothing was changed (pass --allow-downgrade to install it anyway): %w", bin, err)
		}
	}
	// A pre-release asked for by name is older than the final release with the same numbers.
	prerelease := tag != "" && strings.HasPrefix(tag, current+"-")
	if prerelease || vmServerBehind(current, target) {
		return fmt.Errorf("the VM runs %s, newer than %s, nothing was changed; use a newer build, or pass --allow-downgrade", current, target)
	}
	return nil
}
