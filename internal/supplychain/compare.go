package supplychain

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrHostBusy means the comparison was put off because the host is under pressure.
var ErrHostBusy = errors.New("supplychain: host is busy")

// CompareImages scans two registry images for app and returns their counts.
// No registry credentials are given to the scanner, and nothing is stored.
func (s *Service) CompareImages(ctx context.Context, app, oldRef, newRef string) (Counts, Counts, error) {
	// ref: f2e1baddb008
	var none Counts
	if !s.cfg.Enabled || s.deps.Live == nil {
		return none, none, ErrDisabled
	}
	settings, err := s.effectiveSettings(ctx, app)
	if err != nil {
		return none, none, err
	}
	if !settings.Enabled {
		return none, none, ErrNotEnabled
	}
	var out [2]Counts
	for i, ref := range []string{oldRef, newRef} {
		if !imageRefPattern.MatchString(ref) || !strings.Contains(ref, "@sha256:") {
			return none, none, fmt.Errorf("%w: image reference must be pinned by digest", ErrInvalid)
		}
		if s.hostBusy(ctx) {
			return none, none, ErrHostBusy
		}
		sbom, err := s.generateImageSBOM(ctx, "base-image", ref)
		if err != nil {
			return none, none, err
		}
		s.scanMu.Lock()
		sum, err := s.runScan(ctx, "base-image", sbom)
		s.scanMu.Unlock()
		if err != nil {
			return none, none, err
		}
		out[i] = sum.Counts
	}
	return out[0], out[1], nil
}
