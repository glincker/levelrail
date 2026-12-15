package imagesig

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/buildrecord"
	"github.com/glincker/levelrail/internal/docker"
)

// ReasonLevelrailBuild marks an image verified by its signed build record.
const ReasonLevelrailBuild = "levelrail_build"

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
	// BuildRecords finds the signed build record of an image Levelrail built; ok is false when none exists.
	BuildRecords func(ctx context.Context, image, digest string) (rec buildrecord.Signed, ok bool, err error)
	// BuildKey is the control plane key build records are checked against.
	BuildKey func() ed25519.PublicKey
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
	res := g.verify(ctx, app, image, digest, keys, auth)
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

func (g Gate) verify(ctx context.Context, app, image, digest string, keys []string, auth *docker.RegistryAuth) Result {
	timeout := 20 * time.Second
	if g.Timeout != nil {
		timeout = g.Timeout(ctx)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if res, handled := g.verifyBuildRecord(ctx, app, image, digest); handled {
		return res
	}
	// A local image ID is not a registry digest, so cosign has nothing to read.
	if digest == "" || docker.ImageDigestOf(image) != digest {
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

// verifyBuildRecord checks the record of an image Levelrail built itself. It
// reports handled=false when no usable control plane record or key exists, so cosign decides then.
func (g Gate) verifyBuildRecord(ctx context.Context, app, image, digest string) (Result, bool) {
	if g.BuildRecords == nil {
		return Result{}, false
	}
	rec, ok, err := g.BuildRecords(ctx, image, digest)
	if err != nil {
		return Result{Reason: ReasonBadSignature}, true
	}
	if !ok {
		return Result{}, false
	}
	// Only control plane builds verify here; remote builder and other-app records go to cosign.
	if rec.Claims.BuilderNodeID != "" || rec.Claims.BuilderTrust != buildrecord.TierServer || rec.Claims.App != app {
		return Result{}, false
	}
	var pub ed25519.PublicKey
	if g.BuildKey != nil {
		pub = g.BuildKey()
	}
	if len(pub) != ed25519.PublicKeySize {
		return Result{}, false
	}
	if buildrecord.Verify(pub, rec) != nil {
		return Result{Reason: ReasonBadSignature}, true
	}
	if digest == "" || rec.Claims.Digest != digest {
		return Result{Reason: ReasonDigestMismatch}, true
	}
	return Result{Verified: true, Reason: ReasonLevelrailBuild, KeyFingerprint: rec.KeyID}, true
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
