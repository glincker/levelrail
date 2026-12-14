package imagesig

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

// Modes of the per-project policy and the instance default.
const (
	ModeOff     = "off"
	ModeWarn    = "warn"
	ModeEnforce = "enforce"
)

// CodeInvalid is the error code of a deploy stopped by an enforced check.
const CodeInvalid = "image_signature_invalid"

// ErrInvalid is wrapped by every refusal.
var ErrInvalid = errors.New(CodeInvalid)

// ValidMode reports whether m is a policy mode; "" follows the instance default.
func ValidMode(m string) bool {
	// ref: ef480b7bc51b
	return m == "" || m == ModeOff || m == ModeWarn || m == ModeEnforce
}

// Outcome is what a deploy check did with the image.
const (
	OutcomeVerified = "verified"
	OutcomeWarned   = "warned"
	OutcomeBlocked  = "blocked"
)

// Event is one recorded check.
type Event struct {
	App, AttemptID, Image, Digest string
	Mode, Outcome, Reason         string
	KeyFingerprint                string
}

// Gate is the deploy-time check. A project policy mode wins over GlobalMode.
type Gate struct {
	GlobalMode func(ctx context.Context) string
	// Policy returns the project's own mode ("" for none) and PEM keys for app.
	Policy  func(ctx context.Context, app string) (mode string, keys []string, err error)
	Timeout func(ctx context.Context) time.Duration
	// Registry builds the reader for image; nil uses the HTTP registry client.
	Registry func(image string, auth *docker.RegistryAuth, timeout time.Duration) (Registry, error)
	Record   func(ctx context.Context, e Event)
}

// CheckImage runs the check for the image a deploy resolved. It returns nil
// when the mode is off, when the image verifies, and in warn mode on failure.
func (g Gate) CheckImage(ctx context.Context, app, attemptID, image, digest string, auth *docker.RegistryAuth) error {
	mode, keys, err := g.Policy(ctx, app)
	if err != nil {
		mode, keys = g.global(ctx), nil
		if mode == ModeEnforce {
			return fmt.Errorf("%w: policy could not be read", ErrInvalid)
		}
	}
	if mode == "" {
		mode = g.global(ctx)
	}
	if mode != ModeWarn && mode != ModeEnforce {
		return nil
	}
	res := g.verify(ctx, image, digest, keys, auth)
	ev := Event{App: app, AttemptID: attemptID, Image: image, Digest: digest, Mode: mode, Reason: res.Reason, KeyFingerprint: res.KeyFingerprint}
	switch {
	case res.Verified:
		ev.Outcome = OutcomeVerified
	case mode == ModeEnforce:
		ev.Outcome = OutcomeBlocked
	default:
		ev.Outcome = OutcomeWarned
	}
	if g.Record != nil {
		g.Record(ctx, ev)
	}
	if ev.Outcome == OutcomeBlocked {
		return fmt.Errorf("%w: %s", ErrInvalid, Describe(res.Reason))
	}
	return nil
}

func (g Gate) global(ctx context.Context) string {
	if g.GlobalMode == nil {
		return ModeOff
	}
	return strings.TrimSpace(g.GlobalMode(ctx))
}

func (g Gate) verify(ctx context.Context, image, digest string, keys []string, auth *docker.RegistryAuth) Result {
	timeout := 20 * time.Second
	if g.Timeout != nil {
		timeout = g.Timeout(ctx)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if digest == "" {
		return Result{Reason: ReasonNoSignature}
	}
	newReg := g.Registry
	if newReg == nil {
		newReg = func(image string, auth *docker.RegistryAuth, timeout time.Duration) (Registry, error) {
			return NewHTTPRegistry(image, nil, auth, timeout)
		}
	}
	reg, err := newReg(image, auth, timeout)
	if err != nil {
		return Result{Reason: ReasonRegistryError}
	}
	res, err := Verify(ctx, image, digest, keys, reg)
	if err != nil {
		return Result{Reason: ReasonBadSignature}
	}
	return res
}

// Describe turns a reason into operator text.
func Describe(reason string) string {
	switch reason {
	case ReasonNoSignature:
		return "no signature found for this image digest"
	case ReasonBadSignature:
		return "the signature does not match any trusted key"
	case ReasonDigestMismatch:
		return "the signature was made for a different digest"
	case ReasonRegistryError:
		return "the registry could not be read"
	case ReasonNoKeys:
		return "no trusted keys are configured for this project"
	}
	return "signature check failed"
}
