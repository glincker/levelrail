package supplychain

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// failClosed reports whether a missing scan blocks a blocking-mode release. The saved
// setting wins; the legacy env flag only applies while nothing is saved.
func (s *Service) failClosed(ctx context.Context) bool {
	if s.deps.Live == nil {
		return s.cfg.FailClosed
	}
	key := runtimesettings.KeyScanGateOnFailure
	if s.deps.Live.String(ctx, key) == "closed" {
		return true
	}
	return s.cfg.FailClosed && s.deps.Live.Source(ctx, key) == runtimesettings.SourceDefault
}

// scanFailureCause names the failure class without echoing scanner output.
func scanFailureCause(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "scanner timed out"
	case errors.Is(err, errPartsNotScanned):
		return "one image for Intel and ARM servers cannot be scanned, turn that option off in the app's build settings"
	}
	var syn *json.SyntaxError
	var typ *json.UnmarshalTypeError
	if errors.Is(err, ErrUnexpectedReport) || errors.As(err, &syn) || errors.As(err, &typ) {
		return "scanner report was malformed"
	}
	return "scanner failed"
}
