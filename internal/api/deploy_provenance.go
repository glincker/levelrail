package api

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagelife"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

const maxProvenanceCache = 512

// provEntry is one cached lookup. A success stays valid (the bytes behind a
// digest never change); a failure expires after the signature cache TTL.
type provEntry struct {
	p       *imagelife.Provenance
	err     error
	failEnd time.Time
}

// provenanceState caches attestations by pinned image. A nil provenance means
// none attached. Only the deploy gate fills it; display paths just read it.
type provenanceState struct {
	mu       sync.Mutex
	verifier *imagelife.Verifier
	public   *imagelife.Verifier
	cache    map[string]provEntry
	// fetchFn replaces the registry read; tests set it.
	fetchFn func(ctx context.Context, ref string) (*imagelife.Provenance, error)
}

// deployProvenanceResource is the builder and source commit shown on a deploy.
// It is read from an unsigned attestation and is display data only.
type deployProvenanceResource struct {
	Builder   string `json:"builder,omitempty"`
	SourceURI string `json:"source_uri,omitempty"`
	Commit    string `json:"commit,omitempty"`
	// Match is set when both the attested and the deployed commit are known.
	Match *bool `json:"match,omitempty"`
}

func provenanceRuleOn(set policy.Set) bool {
	// ref: e2945efcd6ad
	r, ok := set[policy.RuleProvenanceCommit]
	return ok && (r.Mode == policy.ModeWarn || r.Mode == policy.ModeEnforce || r.Mode == policy.ModeRequire)
}

// pinnedImageRef returns image@digest for the deploy, or "" when no digest is known.
func pinnedImageRef(image, digest string) string {
	if strings.Contains(image, "@sha256:") {
		return image
	}
	if !strings.HasPrefix(digest, "sha256:") || strings.TrimSpace(image) == "" {
		return ""
	}
	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return ""
	}
	return reference.TrimNamed(named).String() + "@" + digest
}

// peek returns a cached success without any registry read.
func (s *provenanceState) peek(ref string) *imagelife.Provenance {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.cache[ref]; ok && e.err == nil {
		return e.p
	}
	return nil
}

// lookup reads the attestation. trustedHost is true for a registry the
// operator configured, which may be private; any other host is dialed through
// the public egress guard so a crafted image reference cannot reach inside.
func (s *provenanceState) lookup(ctx context.Context, ref string, trustedHost bool, failTTL time.Duration) (*imagelife.Provenance, error) {
	s.mu.Lock()
	if e, ok := s.cache[ref]; ok {
		if e.err == nil {
			s.mu.Unlock()
			return e.p, nil
		}
		if time.Now().Before(e.failEnd) {
			s.mu.Unlock()
			return nil, e.err
		}
	}
	fetch := s.fetchFn
	if fetch == nil {
		if s.verifier == nil {
			s.verifier = imagelife.NewVerifier()
			c := netguard.NewClient()
			c.Timeout = s.verifier.HTTP.Timeout
			s.public = &imagelife.Verifier{HTTP: c}
		}
		v := s.public
		if trustedHost {
			v = s.verifier
		}
		fetch = func(ctx context.Context, ref string) (*imagelife.Provenance, error) {
			return v.ReferrerProvenance(ctx, ref, imagelife.Credentials{})
		}
	}
	s.mu.Unlock()
	p, err := fetch(ctx, ref)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache == nil || len(s.cache) >= maxProvenanceCache {
		s.cache = map[string]provEntry{}
	}
	if err != nil {
		if failTTL > 0 {
			s.cache[ref] = provEntry{err: err, failEnd: time.Now().Add(failTTL)}
		}
		return nil, err
	}
	s.cache[ref] = provEntry{p: p}
	return p, nil
}

// attestedProvenance returns the attestation the deploy gate already read. It
// never contacts a registry, so reading a deploy cannot trigger an outbound fetch.
func (rt *Router) attestedProvenance(_ context.Context, image, digest string) *imagelife.Provenance {
	ref := pinnedImageRef(image, digest)
	if ref == "" {
		return nil
	}
	return rt.imageTrust.prov.peek(ref)
}

// attestedProvenanceErr is the gate read: it separates a registry error from a
// missing attestation so the enforced rule can fail closed on the first only.
func (rt *Router) attestedProvenanceErr(ctx context.Context, image, digest string) (*imagelife.Provenance, error) {
	ref := pinnedImageRef(image, digest)
	rs := rt.RuntimeSettings()
	if ref == "" || rs == nil {
		return nil, nil
	}
	vctx, cancel := context.WithTimeout(ctx, durationSeconds(rs.Int(ctx, runtimesettings.KeyPolicySignatureTimeoutSec)))
	defer cancel()
	failTTL := durationMinutes(rs.Int(ctx, runtimesettings.KeyPolicySignatureCacheMin))
	return rt.imageTrust.prov.lookup(vctx, ref, rt.isConfiguredRegistry(ctx, ref), failTTL)
}

// isConfiguredRegistry reports whether ref lives on a registry the operator
// configured (a credential or the built-in registry), which may be private.
func (rt *Router) isConfiguredRegistry(ctx context.Context, ref string) bool {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return false
	}
	host := reference.Domain(named)
	for _, h := range rt.doctorRegistryHosts(ctx) {
		if strings.EqualFold(h, host) {
			return true
		}
	}
	return false
}

func provenanceResource(p *imagelife.Provenance, deployedCommit string) *deployProvenanceResource {
	if p == nil {
		return nil
	}
	res := &deployProvenanceResource{Builder: p.Builder, SourceURI: p.SourceURI, Commit: p.Commit}
	if p.Commit != "" && deployedCommit != "" {
		m := imagelife.CommitMatches(p.Commit, deployedCommit)
		res.Match = &m
	}
	return res
}

// deployProvenance is the display view for a recorded deploy attempt.
func (rt *Router) deployProvenance(ctx context.Context, a store.DeployAttempt) *deployProvenanceResource {
	return provenanceResource(rt.attestedProvenance(ctx, a.Image, a.ImageDigest), a.CommitSHA)
}

// provenanceVerdict evaluates the commit match rule. It returns nil when the
// rule is off. Only a git-built image (an earlier attempt recorded its commit)
// is compared; image-only apps are not applicable.
func (rt *Router) provenanceVerdict(ctx context.Context, set policy.Set, svc store.DesiredService) *policy.ProvenanceVerdict {
	if !provenanceRuleOn(set) || strings.TrimSpace(svc.Image) == "" {
		return nil
	}
	var deployed, digest string
	if rt.deployAttempts != nil {
		err := rt.walkDeployAttempts(ctx, svc.Name, func(a store.DeployAttempt) bool {
			sameBuild := a.Image == svc.Image || a.ImageDigest != "" && a.ImageDigest == docker.ImageDigestOf(svc.Image) && a.Image == docker.UnpinImageRef(svc.Image)
			if !sameBuild || a.CommitSHA == "" {
				return false
			}
			deployed, digest = a.CommitSHA, a.ImageDigest
			return true
		})
		if err != nil {
			rt.logger.Warn("api: deploy attempts not read for provenance", slog.String("error", err.Error()))
			return &policy.ProvenanceVerdict{Applicable: true, LookupFailed: true}
		}
	}
	if deployed == "" {
		return &policy.ProvenanceVerdict{}
	}
	p, err := rt.attestedProvenanceErr(ctx, svc.Image, digest)
	if err != nil {
		rt.logger.Warn("api: image provenance not read", slog.String("error", err.Error()))
		return &policy.ProvenanceVerdict{Applicable: true, LookupFailed: true, Deployed: deployed}
	}
	if p == nil || p.Commit == "" {
		return &policy.ProvenanceVerdict{Applicable: true, Deployed: deployed}
	}
	return &policy.ProvenanceVerdict{Applicable: true, Found: true, Attested: p.Commit, Deployed: deployed,
		Match: imagelife.CommitMatches(p.Commit, deployed)}
}
