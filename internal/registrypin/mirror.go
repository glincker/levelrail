package registrypin

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"

	"github.com/distribution/reference"
)

var prefixPattern = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?(:[0-9]{1,5})?(/[a-zA-Z0-9._-]+)*$`)

// Validate accepts an empty prefix or host[:port][/path] with no scheme.
func Validate(prefix string) error {
	// ref: 1aea1f4edc67
	p := strings.TrimSpace(prefix)
	if p == "" {
		return nil
	}
	if strings.Contains(p, "://") {
		return fmt.Errorf("must not include a scheme such as https://")
	}
	if strings.HasSuffix(p, "/") || !prefixPattern.MatchString(p) {
		return fmt.Errorf("must be a hostname with an optional path, for example m.daocloud.io")
	}
	return nil
}

// Apply prepends the prefix to ref. A tag or digest in ref is never touched,
// an invalid or empty prefix leaves ref as is, and an already mirrored ref is
// returned unchanged so repeated calls are safe.
func Apply(ref, prefix string) string {
	p := strings.TrimSpace(prefix)
	if p == "" || ref == "" || Validate(p) != nil {
		return ref
	}
	if strings.HasPrefix(ref, p+"/") {
		return ref
	}
	return p + "/" + ref
}

// PublicRegistries are the upstreams the catch-all prefix mirrors. Any other
// host (a company or built-in registry) is pulled directly unless a rule names it.
var PublicRegistries = []string{
	"docker.io", "ghcr.io", "quay.io", "registry.k8s.io", "gcr.io", "public.ecr.aws",
	"mcr.microsoft.com", "lscr.io", "docker.elastic.co", "registry.gitlab.com",
}

// Mirror is the live image mirror policy. The zero value rewrites nothing.
type Mirror struct {
	// Prefix goes in front of a public registry host.
	Prefix string
	// Rules are "registry=target" entries; the target replaces the registry host.
	Rules []string
	// PlatformPrefix is the saved prefix even when Prefix is off: the control plane's own
	// images are pulled from under it and need the login. It rewrites nothing.
	PlatformPrefix string
}

// ValidateRule accepts one "registry=host[/path]" entry.
func ValidateRule(item string) error {
	// ref: 3918245851e6
	from, to, ok := strings.Cut(strings.TrimSpace(item), "=")
	if !ok || from == "" || to == "" || strings.Contains(from, "/") || Validate(from) != nil || Validate(to) != nil {
		return fmt.Errorf("must be registry=host/path without a scheme, for example docker.io=art.example.com/dockerhub")
	}
	return nil
}

// Targets maps each mirrored upstream host to where its repositories live.
func (m Mirror) Targets() map[string]string {
	out := map[string]string{}
	if p := strings.TrimSpace(m.Prefix); p != "" && Validate(p) == nil {
		for _, h := range PublicRegistries {
			out[h] = p + "/" + h
		}
	}
	for _, r := range m.Rules {
		if ValidateRule(r) == nil {
			from, to, _ := strings.Cut(strings.TrimSpace(r), "=")
			out[from] = to
		}
	}
	return out
}

// Rewrite returns where ref is pulled from, keeping tag and digest. false means
// ref is not mirrored (no policy, an image ID, an unlisted or already mirrored host).
func (m Mirror) Rewrite(ref string) (string, bool) {
	if (m.Prefix == "" && len(m.Rules) == 0) || strings.HasPrefix(ref, "sha256:") {
		return ref, false
	}
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return ref, false
	}
	target, ok := m.Targets()[reference.Domain(named)]
	if !ok {
		return ref, false
	}
	named = reference.TagNameOnly(named)
	out := target + "/" + reference.Path(named)
	if t, ok := named.(reference.Tagged); ok {
		out += ":" + t.Tag()
	}
	if d, ok := named.(reference.Digested); ok {
		out += "@" + d.Digest().String()
	}
	return out, true
}

// Source reads the live policy.
type Source func(context.Context) Mirror

// Login returns the saved login for host, or ok false.
type Login func(ctx context.Context, host string) (username, password string, ok bool)

var live atomic.Pointer[struct {
	source Source
	login  Login
}]

// SetLive wires the saved settings and the credential lookup in at boot. A nil
// source turns mirroring off, which is also the state of a process that never calls it.
func SetLive(source Source, login Login) {
	live.Store(&struct {
		source Source
		login  Login
	}{source, login})
}

type overrideKey struct{}

type policy struct {
	mirror Mirror
	login  Login
}

// WithOverride makes ctx use this policy instead of the saved one. The agent uses it for the
// policy one request carried; the zero Mirror turns mirroring off.
func WithOverride(ctx context.Context, m Mirror, login Login) context.Context {
	return context.WithValue(ctx, overrideKey{}, policy{mirror: m, login: login})
}

// Current is the policy in force now.
func Current(ctx context.Context) Mirror {
	if p, ok := ctx.Value(overrideKey{}).(policy); ok {
		return p.mirror
	}
	if l := live.Load(); l != nil && l.source != nil {
		return l.source(ctx)
	}
	return Mirror{}
}

// Image is Rewrite under the live policy, returning ref when it is not mirrored.
func Image(ctx context.Context, ref string) string {
	out, _ := Current(ctx).Rewrite(ref)
	return out
}

// Platform is where the control plane's own images (BuildKit, agent) come from: a matching
// rule wins, otherwise prefix applies even when mirroring of all pulls is off.
func Platform(ctx context.Context, image, prefix string) string {
	if to, ok := Current(ctx).Rewrite(image); ok {
		return to
	}
	return Apply(image, prefix)
}

// Covers reports whether host/repo sits under one of the mirror target paths.
func (m Mirror) Covers(host, repo string) bool {
	full := strings.ToLower(host + "/" + repo)
	for _, t := range m.Targets() {
		if strings.HasPrefix(full, strings.ToLower(t)+"/") {
			return true
		}
	}
	return false
}

// PlatformCredential is the mirror login for one of the control plane's own images, which
// sit under a mirror target or under the saved prefix.
func PlatformCredential(ctx context.Context, ref string) (username, password string, ok bool) {
	m := Current(ctx)
	host, repo, _ := strings.Cut(ref, "/")
	p := strings.ToLower(strings.TrimSpace(m.PlatformPrefix))
	if m.Covers(host, repo) || (p != "" && Validate(p) == nil && strings.HasPrefix(strings.ToLower(ref), p+"/")) {
		if login := loginFor(ctx); login != nil {
			return login(ctx, host)
		}
	}
	return "", "", false
}

func loginFor(ctx context.Context) Login {
	if p, has := ctx.Value(overrideKey{}).(policy); has {
		return p.login
	}
	if l := live.Load(); l != nil {
		return l.login
	}
	return nil
}

// Credential returns the mirror login for host, only when host serves a mirror target.
func Credential(ctx context.Context, host string) (username, password string, ok bool) {
	login := loginFor(ctx)
	if login == nil {
		return "", "", false
	}
	for _, t := range Current(ctx).Targets() {
		if h, _, _ := strings.Cut(t, "/"); strings.EqualFold(h, host) {
			return login(ctx, host)
		}
	}
	return "", "", false
}
