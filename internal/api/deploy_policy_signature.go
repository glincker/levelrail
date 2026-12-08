package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"

	"github.com/glincker/levelrail/internal/imagelife"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const tufCacheDirName = "sigstore-tuf"

// imageTrustState holds the signature verifier and the verified-verdict cache.
type imageTrustState struct {
	mu       sync.Mutex
	verifier *imagelife.TrustVerifier
	verdicts map[string]time.Time
	root     root.TrustedMaterial
	rootAt   time.Time
	// verifyFn replaces the registry check; tests set it.
	verifyFn func(ctx context.Context, image string, signers []policy.Signer) policy.SignatureVerdict
	prov     provenanceState
}

// signatureRuleOn reports whether the effective policy asks for a signature check.
func signatureRuleOn(set policy.Set) bool {
	r, ok := set[policy.RuleRequireSignature]
	return ok && (r.Mode == policy.ModeWarn || r.Mode == policy.ModeEnforce)
}

// trustedSignerCount returns how many signers are configured. known is false
// when runtime settings are unavailable, so callers do not guess.
func (rt *Router) trustedSignerCount(ctx context.Context) (n int, known bool) {
	rs := rt.RuntimeSettings()
	if rs == nil {
		return 0, false
	}
	signers, err := policy.ParseSigners(rs.List(ctx, runtimesettings.KeyPolicyImageSigners))
	if err != nil {
		return 0, true
	}
	return len(signers), true
}

// signatureVerdictNote renders a verdict for the app event trail.
func signatureVerdictNote(v *policy.SignatureVerdict) string {
	if v.Status == policy.SigVerified {
		if v.Signer == "" {
			return "verified (" + v.Reason + ")"
		}
		return "verified, signer " + v.Signer
	}
	reason := v.Reason
	if reason == "" {
		reason = v.Status
	}
	return v.Status + ": " + reason
}

// signatureVerdict checks image against the trusted signer list. It returns
// nil when the rule is off so no registry read happens. Every failure path
// returns an unverifiable or rejecting verdict, never a pass.
func (rt *Router) signatureVerdict(ctx context.Context, set policy.Set, image string) *policy.SignatureVerdict {
	if !signatureRuleOn(set) || strings.TrimSpace(image) == "" {
		return nil
	}
	rs := rt.RuntimeSettings()
	if rs == nil {
		return &policy.SignatureVerdict{Status: policy.SigUnverifiable, Reason: policy.ReasonNoTrustedSigners}
	}
	items := rs.List(ctx, runtimesettings.KeyPolicyImageSigners)
	signers, err := policy.ParseSigners(items)
	if err != nil || len(signers) == 0 {
		return &policy.SignatureVerdict{Status: policy.SigUnverifiable, Reason: policy.ReasonNoTrustedSigners}
	}
	ttl := time.Duration(rs.Int(ctx, runtimesettings.KeyPolicySignatureCacheMin)) * time.Minute
	key := signatureCacheKey(image, items)
	st := &rt.imageTrust
	if ttl > 0 && st.cachedVerified(key, ttl) {
		return &policy.SignatureVerdict{Status: policy.SigVerified, Reason: "cached"}
	}
	timeout := time.Duration(rs.Int(ctx, runtimesettings.KeyPolicySignatureTimeoutSec)) * time.Second
	vctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	v := st.trust(rt, ttl).Verify(vctx, image, signers, imagelife.Credentials{})
	if v.Status == policy.SigVerified && ttl > 0 {
		st.remember(key)
	}
	if v.Status != policy.SigVerified {
		rt.logger.Warn("api: image signature not verified", slog.String("status", v.Status), slog.String("reason", v.Reason))
	}
	return &v
}

func durationMinutes(n int) time.Duration { return time.Duration(n) * time.Minute }

func durationSeconds(n int) time.Duration { return time.Duration(n) * time.Second }

func signatureCacheKey(image string, signers []string) string {
	sorted := append([]string(nil), signers...)
	sort.Strings(sorted)
	sum := sha256.Sum256([]byte(image + "\x00" + strings.Join(sorted, "\x00")))
	return hex.EncodeToString(sum[:])
}

func (s *imageTrustState) cachedVerified(key string, ttl time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	at, ok := s.verdicts[key]
	return ok && time.Since(at) < ttl
}

func (s *imageTrustState) remember(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.verdicts == nil || len(s.verdicts) > 1024 {
		s.verdicts = map[string]time.Time{}
	}
	s.verdicts[key] = time.Now()
}

func (s *imageTrustState) trust(rt *Router, rootTTL time.Duration) *imagelife.TrustVerifier {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.verifier == nil {
		s.verifier = imagelife.NewTrustVerifier(func(ctx context.Context) (root.TrustedMaterial, error) {
			return s.loadRoot(ctx, rt.dataDir, rootTTL)
		})
	}
	return s.verifier
}

// loadRoot fetches the Sigstore trusted root, reusing a recent copy so a
// busy deploy window does not hit the TUF mirror for every check.
func (s *imageTrustState) loadRoot(ctx context.Context, dataDir string, ttl time.Duration) (root.TrustedMaterial, error) {
	s.mu.Lock()
	if s.root != nil && ttl > 0 && time.Since(s.rootAt) < ttl {
		tr := s.root
		s.mu.Unlock()
		return tr, nil
	}
	s.mu.Unlock()
	opts := tuf.DefaultOptions()
	if dataDir != "" {
		opts.CachePath = filepath.Join(dataDir, tufCacheDirName)
	}
	type result struct {
		tr  *root.TrustedRoot
		err error
	}
	done := make(chan result, 1)
	go func() {
		tr, err := root.FetchTrustedRootWithOptions(opts)
		done <- result{tr, err}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-done:
		if r.err != nil {
			return nil, r.err
		}
		s.mu.Lock()
		s.root, s.rootAt = r.tr, time.Now()
		s.mu.Unlock()
		return r.tr, nil
	}
}
