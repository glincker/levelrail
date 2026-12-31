package supplychain

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

var imageRefPattern = lazyre.New(`^[a-zA-Z0-9][a-zA-Z0-9._:/@-]{0,511}$`)

// ErrImageSBOMTooLarge means the generated document hit the size cap.
var ErrImageSBOMTooLarge = errors.New("supplychain: image sbom exceeds the size limit")

// imageSBOMCommand is the scanner command that prints a CycloneDX SBOM for a
// registry image to stdout.
func imageSBOMCommand(scanner, ref string) ([]string, map[string]string, error) {
	switch scanner {
	case ScannerTrivy:
		return []string{"image", "--format", "cyclonedx", "--quiet", "--cache-dir", cachePath, ref},
			map[string]string{"TRIVY_NO_PROGRESS": "true"}, nil
	case ScannerGrype:
		return []string{ref, "-o", "cyclonedx-json", "-q"},
			map[string]string{"GRYPE_DB_CACHE_DIR": cachePath, "GRYPE_CHECK_FOR_APP_UPDATE": "false"}, nil
	}
	return nil, nil, fmt.Errorf("%w: scanner must be trivy or grype", ErrInvalid)
}

func (s *Service) imageSBOMEnabled(ctx context.Context) bool {
	return s.deps.Live != nil && s.deps.Live.String(ctx, runtimesettings.KeyImageSBOMEnabled) == "true"
}

// AfterImage is the deploy hook for prebuilt registry images. It does
// nothing unless the instance setting and the app's scanning are both on.
// A failed generation never blocks a release unless the app's gate is
// blocking and the scan gate is set to fail closed.
func (s *Service) AfterImage(ctx context.Context, app, attemptID, image string) error {
	if !s.cfg.Enabled || !s.imageSBOMEnabled(ctx) {
		return nil
	}
	settings, err := s.effectiveSettings(ctx, app)
	if err != nil || !settings.Enabled {
		return nil
	}
	if !imageRefPattern.MatchString(image) {
		s.log.Warn("supplychain: image sbom skipped, reference not scannable", slog.String("app", app))
		return nil
	}
	if s.hostBusy(ctx) {
		s.log.Info("supplychain: image sbom skipped, host is busy", slog.String("app", app))
		return nil
	}
	sbom, genErr := s.generateImageSBOM(ctx, attemptID, image)
	if genErr != nil {
		s.log.Warn("supplychain: image sbom failed", slog.String("app", app), slog.String("error", scanFailureCause(genErr)))
		return s.applyGate(ctx, settings, &Record{App: app}, nil, genErr)
	}
	return s.AfterBuild(ctx, app, attemptID, build.Attestations{SBOM: sbom})
}

func (s *Service) generateImageSBOM(ctx context.Context, attemptID, image string) ([]byte, error) {
	cmd, env, err := imageSBOMCommand(s.cfg.Scanner, image)
	if err != nil {
		return nil, err
	}
	maxBytes := int64(s.deps.Live.Int(ctx, runtimesettings.KeyImageSBOMMaxMB)) << 20
	timeout := time.Duration(s.deps.Live.Int(ctx, runtimesettings.KeyImageSBOMTimeoutSec)) * time.Second
	pullCtx, cancelPull := context.WithTimeout(ctx, s.cfg.PullTimeout)
	_, _, err = s.deps.Runner.EnsureImageID(pullCtx, s.cfg.Image)
	cancelPull()
	if err != nil {
		return nil, fmt.Errorf("supplychain: scanner image %q unavailable: %w", s.cfg.Image, err)
	}
	if attemptID == "" {
		attemptID = "adhoc"
	}
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := s.deps.Runner.RunOneShot(runCtx, docker.OneShotSpec{
		Name:    s.deps.Namespace + "-sbom-" + hex.EncodeToString(suffix),
		Image:   s.cfg.Image,
		Command: cmd,
		Env:     env,
		Labels: map[string]string{
			s.roleLabel():                         roleValue,
			s.deps.Namespace + ".scan-deployment": attemptID,
		},
		Volumes:     map[string]string{s.deps.Namespace + "-scanner-cache": cachePath},
		MemoryBytes: s.cfg.MemoryMB << 20,
		NanoCPUs:    int64(s.cfg.CPUs * 1e9),
		PidsLimit:   scanPidsLimit,
		MaxOutput:   maxBytes,
	})
	if err != nil {
		return nil, fmt.Errorf("supplychain: run sbom generator: %w", err)
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("supplychain: sbom generator exited %d: %s", res.ExitCode, tail(string(res.Stderr), 400))
	}
	if int64(len(res.Stdout)) >= maxBytes {
		return nil, ErrImageSBOMTooLarge
	}
	return res.Stdout, nil
}
