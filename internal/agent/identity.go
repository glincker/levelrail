package agent

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/version"
)

// Leaf parses the identity's client certificate.
func (id *Identity) Leaf() (*x509.Certificate, error) {
	return parseCertPEM(id.ClientCertPEM)
}

// Expired reports whether the identity's certificate is past its NotAfter,
// treating an unparseable certificate as expired.
func (id *Identity) Expired(now time.Time) bool {
	leaf, err := id.Leaf()
	return err != nil || !now.Before(leaf.NotAfter)
}

// validateIssued checks a certificate the control plane just issued: it
// names nodeID, is for keyPEM's key, and chains to caPEM for client auth.
func validateIssued(nodeID string, certPEM, keyPEM, caPEM []byte, now time.Time) error {
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return fmt.Errorf("agent: issued certificate does not match the local key: %w", err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return fmt.Errorf("agent: parse issued certificate: %w", err)
	}
	if nodeID != "" && leaf.Subject.CommonName != nodeID {
		return fmt.Errorf("agent: issued certificate names %q, want %q", leaf.Subject.CommonName, nodeID)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return fmt.Errorf("agent: no valid CA certificate to verify the issued certificate")
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		return fmt.Errorf("agent: issued certificate does not verify against the CA: %w", err)
	}
	return nil
}

// IdentityHolder is the agent's in-memory current identity, swapped after a
// renewal so the next connection presents the new certificate without a
// restart.
type IdentityHolder struct {
	mu sync.RWMutex
	id *Identity
}

// NewIdentityHolder wraps id.
func NewIdentityHolder(id *Identity) *IdentityHolder {
	return &IdentityHolder{id: id}
}

// Current returns the identity in use.
func (h *IdentityHolder) Current() *Identity {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.id
}

// Set replaces the identity in use.
func (h *IdentityHolder) Set(id *Identity) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.id = id
}

// LocalAgentInfo describes this agent binary and the machine it runs on.
func LocalAgentInfo() *agentpb.AgentInfo {
	return &agentpb.AgentInfo{
		Version: version.Version, Commit: buildCommit(), Os: runtime.GOOS, Arch: runtime.GOARCH,
		Capabilities: agentCapabilities(),
	}
}

// CapContainerSpecSecurity means the agent applies userns, security-opt,
// device, user and bind mount fields of a container spec.
const CapContainerSpecSecurity = "container_spec_security"

// CapContainerSpecWorkdir means the agent applies ContainerSpec.WorkingDir;
// an older agent would start the process in the image's WORKDIR instead.
const CapContainerSpecWorkdir = "container_spec_workdir"

// CapContainerSpecRuntime means the agent applies the spec's runtime options
// (tmpfs, ulimits, init, stop timeout, sysctls, cap_drop, pids limit).
const CapContainerSpecRuntime = "container_spec_runtime"

// CapRegistryBearer means the agent pulls with the spec's registry bearer token. An older agent
// ignores it, so the control plane does not send the token there.
const CapRegistryBearer = "registry_bearer"

// CapContainerSpecFiles means the agent writes the spec's inline files into
// the container before starting it.
const CapContainerSpecFiles = "container_spec_files"

// CapBuildNetwork means the agent honours a dispatched build's network mode.
// An older agent ignores the field and would run the build open.
const CapBuildNetwork = "build_network"

// ErrAgentLacksBuildNetwork refuses a restricted-network build on an agent that cannot enforce it.
var ErrAgentLacksBuildNetwork = errors.New("agent: build node agent too old to enforce security.build_network, upgrade the agent or set the build network to open")

// CapBuildPush means the agent can push a build's image to a registry by digest with a job token.
const CapBuildPush = "build_push"

// CapBuildDriverV1 means the agent honors a dispatched build's driver and platform fields and lists the drivers it runs.
const CapBuildDriverV1 = "build_driver_v1"

// ErrAgentLacksBuildDriver refuses a build that needs a driver the node's agent does not run.
var ErrAgentLacksBuildDriver = errors.New("agent: this build node does not offer the requested build driver")

// CapExitTimes means the agent sends exit state start and finish times, so zero means never started.
const CapExitTimes = "exit_times"

// ErrAgentLacksCapability is returned when a spec needs a feature the node's
// agent did not advertise, so it would be silently dropped.
var ErrAgentLacksCapability = errors.New("agent: node agent too old for this container spec, upgrade the agent")

func buildCommit() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			return s.Value
		}
	}
	return ""
}
