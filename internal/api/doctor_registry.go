package api

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/registryvendor"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/dockerhub"
)

// defaultDoctorRegistryPort is the TLS port every OCI registry this
// check probes (Docker Hub, a configured external credential's host, the
// built-in registry) serves its API on.
const defaultDoctorRegistryPort = 443

// defaultDoctorRegistryHost is probed whenever no registry credential and
// no built-in registry are configured: apps still pull public images from
// Docker Hub by default, so this is the one outbound dependency that
// exists even on an otherwise unconfigured instance.
const defaultDoctorRegistryHost = "registry-1.docker.io"

// doctorCheckRegistryReachability probes outbound TCP reachability to
// every registry host this control plane actually pulls or pushes
// against: each configured external registry credential
// (RegistryCredential.RegistryHost), the built-in registry's own host
// when enabled, and the Docker Hub default when neither is configured.
// This is the gap the real 2-node verification run into: "is Docker
// running" says nothing about whether the registry a build or deploy
// needs is actually reachable from this host.
func (rt *Router) doctorCheckRegistryReachability(ctx context.Context) []doctorCheckResource {
	hosts := rt.doctorRegistryHosts(ctx)
	out := make([]doctorCheckResource, len(hosts))
	var wg sync.WaitGroup
	for i, host := range hosts {
		wg.Add(1)
		go func(i int, host string) {
			defer wg.Done()
			out[i] = rt.doctorCheckOneRegistry(ctx, host)
		}(i, host)
	}
	wg.Wait()
	return out
}

// doctorRegistryHosts collects every distinct registry host worth
// probing, falling back to defaultDoctorRegistryHost when no credential
// and no built-in registry are configured.
func (rt *Router) doctorRegistryHosts(ctx context.Context) []string {
	seen := make(map[string]bool)
	var hosts []string
	add := func(h string) {
		if h == "" || seen[h] {
			return
		}
		seen[h] = true
		hosts = append(hosts, h)
	}

	if rt.registryCredentials != nil {
		if creds, err := rt.registryCredentials.ListRegistryCredentials(ctx); err == nil {
			for _, c := range creds {
				add(c.RegistryHost)
			}
		}
	}
	if rt.registry != nil {
		if settings, err := rt.registry.GetRegistrySettings(ctx); err == nil && settings.Enabled {
			add(settings.Host)
		}
	}
	if len(hosts) == 0 {
		add(defaultDoctorRegistryHost)
	}
	return hosts
}

// doctorCheckOneRegistry dials host:443 from this host itself. Degrades
// to warn, never fail: a registry an operator has genuinely no plans to
// pull from soon (a private registry that's temporarily down, for
// instance) is a heads-up, not a broken control plane.
func (rt *Router) doctorCheckOneRegistry(ctx context.Context, host string) doctorCheckResource {
	code := "registry_reachability_" + host
	name := fmt.Sprintf("Registry reachability (%s)", host)
	const docsPath = "/troubleshooting#registry-reachability-failed"

	addr := net.JoinHostPort(host, strconv.Itoa(defaultDoctorRegistryPort))
	conn, err := rt.doctorDialContextOrDefault()(ctx, "tcp", addr)
	if err != nil {
		return doctorCheckResource{
			Code: code, Name: name, Status: doctorStatusWarn,
			Message:  fmt.Sprintf("could not reach %s: %s", addr, err),
			Fix:      fmt.Sprintf("Confirm this host can make outbound HTTPS connections to %s (egress firewall rules, any HTTP(S)_PROXY settings). Builds and deploys that pull or push images here will fail until it's reachable.", host),
			DocsPath: docsPath,
		}
	}
	_ = conn.Close()
	return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: fmt.Sprintf("%s is reachable", addr)}
}

// doctorMirrorProbeHosts are the three hosts a default install fetches
// releases and images from; they are fixed by where the project publishes.
var doctorMirrorProbeHosts = []string{"github.com", "ghcr.io", "registry-1.docker.io"}

// doctorCheckMirrorReachability dials the default release and image hosts
// with a short timeout and, when any fails, points to the mirror setup page.
// Warn only: a host behind a working mirror or proxy is still fine.
func (rt *Router) doctorCheckMirrorReachability(ctx context.Context) doctorCheckResource {
	const code = "registry_mirror_reachability"
	const name = "Release and image host reachability"
	ctx, cancel := context.WithTimeout(ctx, rt.doctorNetworkTimeoutOrDefault())
	defer cancel()

	failed := make([]string, len(doctorMirrorProbeHosts))
	var wg sync.WaitGroup
	for i, host := range doctorMirrorProbeHosts {
		wg.Add(1)
		go func(i int, host string) {
			defer wg.Done()
			addr := net.JoinHostPort(host, strconv.Itoa(defaultDoctorRegistryPort))
			conn, err := rt.doctorDialContextOrDefault()(ctx, "tcp", addr)
			if err != nil {
				failed[i] = host
				return
			}
			_ = conn.Close()
		}(i, host)
	}
	wg.Wait()

	var bad []string
	for _, h := range failed {
		if h != "" {
			bad = append(bad, h)
		}
	}
	if len(bad) == 0 {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "github.com, ghcr.io and Docker Hub are reachable"}
	}
	return doctorCheckResource{
		Code: code, Name: name, Status: doctorStatusWarn,
		Message:  fmt.Sprintf("could not reach %s from this host", strings.Join(bad, ", ")),
		Fix:      "If this network restricts these hosts (for example mainland China), set a registry mirror: the registry.mirror_prefix or registry.mirror_fallbacks setting (docker.io, quay.io, then ghcr.io) and the Docker daemon registry-mirrors option. Setup steps are on the install-from-china page.",
		DocsPath: "/install-from-china",
	}
}

// doctorCheckDockerHub reports the health of each stored Docker Hub token
// and, from the cached quota reading, how many pulls are left. No row when
// no Docker Hub credential exists.
func (rt *Router) doctorCheckDockerHub(ctx context.Context) []doctorCheckResource {
	if rt.registryCredentials == nil {
		return nil
	}
	creds, err := rt.registryCredentials.ListRegistryCredentials(ctx)
	if err != nil {
		return nil
	}
	var out []doctorCheckResource
	for _, c := range creds {
		if !registryvendor.IsDockerHubHost(c.RegistryHost) {
			continue
		}
		out = append(out, rt.doctorDockerHubCredential(c))
		if row, ok := rt.doctorDockerHubLimit(ctx, c); ok {
			out = append(out, row)
		}
	}
	return out
}

func (rt *Router) doctorDockerHubCredential(c store.RegistryCredential) doctorCheckResource {
	res := doctorCheckResource{Code: "dockerhub_credential_" + c.Name, Name: fmt.Sprintf("Docker Hub token (%s)", c.Name), DocsPath: "/private-registries#docker-hub"}
	switch {
	case c.LastRefreshError == registryvendor.DockerHubRejected:
		res.Status, res.Message = doctorStatusFail, "Docker Hub rejected this token"
		res.Fix = "Create a new token on Docker Hub and update this credential under Integrations."
	case c.LastRefreshError != "":
		res.Status, res.Message = doctorStatusWarn, "the last Docker Hub check failed: "+c.LastRefreshError
		res.Fix = "Check outbound access to hub.docker.com and auth.docker.io, then open the credential to re-check it."
	case c.LastRefreshedAt == nil:
		res.Status, res.Message = doctorStatusUnknown, "this token has not been checked against Docker Hub yet"
	default:
		res.Status, res.Message = doctorStatusOK, "Docker Hub accepted this token"
	}
	return res
}

func (rt *Router) doctorDockerHubLimit(ctx context.Context, c store.RegistryCredential) (doctorCheckResource, bool) {
	client := rt.dockerHubAccount()
	if client == nil || rt.registryCredentialSecrets == nil || c.LastRefreshError == registryvendor.DockerHubRejected {
		return doctorCheckResource{}, false
	}
	token, err := rt.registryCredentialSecrets.Resolve(ctx, store.RegistryCredentialSecretsKey(c.ID), "password")
	if err != nil {
		return doctorCheckResource{}, false
	}
	lctx, cancel := context.WithTimeout(ctx, rt.doctorNetworkTimeoutOrDefault())
	defer cancel()
	lim, at, cached, err := client.CachedPullLimits(lctx, dockerhub.Credentials{Username: c.Username, Token: token}, rt.dockerHubCacheTTL(ctx), false)
	if err != nil || !lim.Known {
		return doctorCheckResource{}, false
	}
	l := rt.toDockerHubLimits(ctx, c.ID, lim, at, cached)
	res := doctorCheckResource{
		Code: "dockerhub_limit_" + c.Name, Name: fmt.Sprintf("Docker Hub pull limit (%s)", c.Name),
		Message:  fmt.Sprintf("%d of %d pulls left in this window", lim.Remaining, lim.Limit),
		DocsPath: "/private-registries#docker-hub",
	}
	switch {
	case lim.Remaining <= 0:
		res.Status, res.Fix = doctorStatusFail, "Pulls from Docker Hub are refused until the window resets. Wait, or use a token on a plan with a higher limit."
	case l.Low:
		res.Status, res.Fix = doctorStatusWarn, "Few Docker Hub pulls are left. Pull less often, or use a token on a plan with a higher limit."
	default:
		res.Status = doctorStatusOK
	}
	return res, true
}
