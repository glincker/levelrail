package api

import (
	"context"
	"github.com/glincker/levelrail/internal/cloudmeta"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/registrypin"
	"github.com/glincker/levelrail/internal/runtimesettings/registrymirror"
	"github.com/glincker/levelrail/internal/version"
	"net"
	"strconv"
	"strings"
	"time"
)

// Join token lifetime bounds: short by default, never longer than a day,
// since a leaked unredeemed token enrolls an arbitrary machine.
const (
	minNodeJoinTokenTTL = time.Minute
	maxNodeJoinTokenTTL = 24 * time.Hour
)

// WithNodeJoinTokenTTL sets how long a dashboard or CLI join token stays
// redeemable, clamped to [1m, 24h]. Zero keeps the 15 minute default.
func WithNodeJoinTokenTTL(d time.Duration) Option {
	return func(rt *Router) { rt.joinTokenTTL = clampJoinTokenTTL(d) }
}

func clampJoinTokenTTL(d time.Duration) time.Duration {
	switch {
	case d <= 0:
		return nodeJoinTokenTTL
	case d < minNodeJoinTokenTTL:
		return minNodeJoinTokenTTL
	case d > maxNodeJoinTokenTTL:
		return maxNodeJoinTokenTTL
	}
	return d
}

func (rt *Router) effectiveJoinTokenTTL() time.Duration {
	if rt.joinTokenTTL > 0 {
		return rt.joinTokenTTL
	}
	return nodeJoinTokenTTL
}

// createNodeJoinTokenRequest is the optional body of POST /api/v1/nodes/join-tokens.
type createNodeJoinTokenRequest struct {
	ControlPlaneAddr string `json:"control_plane_addr"`
	NodeName         string `json:"node_name"`
	Mesh             bool   `json:"mesh"`
	// Provider, Region and Zone are optional manual failure-domain labels the
	// agent reports on first contact. Left empty, the agent auto-detects them.
	Provider string `json:"provider,omitempty"`
	Region   string `json:"region,omitempty"`
	Zone     string `json:"zone,omitempty"`
	// BuildTrust is server (default), managed or personal; personal needs Builder.
	BuildTrust string `json:"build_trust,omitempty"`
	// Builder makes the node build-only: it never receives app workloads.
	Builder bool `json:"builder,omitempty"`
}

// joinDomain is the validated manual failure-domain labels for a join command.
type joinDomain struct{ Provider, Region, Zone string }

func (d joinDomain) env() []string {
	var out []string
	for _, kv := range [][2]string{{cloudmeta.EnvProvider, d.Provider}, {cloudmeta.EnvRegion, d.Region}, {cloudmeta.EnvZone, d.Zone}} {
		if kv[1] != "" {
			out = append(out, kv[0]+"="+kv[1])
		}
	}
	return out
}

// validJoinDomain accepts only values that are already valid node labels, so
// nothing interpolated into the shell command can carry shell syntax.
func validJoinDomain(req createNodeJoinTokenRequest) (joinDomain, error) {
	d := joinDomain{Provider: req.Provider, Region: req.Region, Zone: req.Zone}
	labels := map[string]string{}
	for k, v := range map[string]string{"provider": d.Provider, "region": d.Region, "zone": d.Zone} {
		if v != "" {
			labels[k] = v
		}
	}
	return d, placement.ValidateLabels(labels)
}

// joinCommands are ready-to-paste commands that enroll a server with one token.
type joinCommands struct {
	Docker string `json:"docker"`
	// Podman runs the agent container against the rootful podman.socket.
	Podman string `json:"podman"`
	Binary string `json:"binary"`
	// MacOS is only set while the macos-agent feature is on, so a UI never
	// shows an install command for an agent that is not shipped yet.
	MacOS string `json:"macos,omitempty"`
	// CloudInit is a cloud-init user-data for a blank machine: installs Docker and enrolls the agent. Set only with a node name.
	CloudInit string `json:"cloud_init,omitempty"`
}

// macOSEnv is the join env the macOS agent needs: the same inputs as the
// binary form without the Linux identity path or the mesh settings.
func macOSEnv(addr, token, caFingerprint, nodeName string) []string {
	env := []string{"APP_CONTROL_PLANE_ADDR=" + addr, "APP_JOIN_TOKEN=" + token}
	if caFingerprint != "" {
		env = append(env, "APP_CA_FINGERPRINT="+caFingerprint)
	}
	if nodeName != "" {
		env = append(env, "APP_NODE_NAME="+nodeName)
	}
	return env
}

// defaultControlPlaneAddr is where agents dial, from APP_AGENT_ADVERTISE_HOST, or "".
func (rt *Router) defaultControlPlaneAddr() string {
	host := rt.advertiseHost()
	if host == "" || rt.doctorAgentAdvertisePort == 0 {
		return ""
	}
	return net.JoinHostPort(host, strconv.Itoa(rt.doctorAgentAdvertisePort))
}

// buildJoinCommands renders the docker and binary join commands. Every
// interpolated value is validated by the caller or generated server side,
// so nothing here can inject shell syntax.
func (rt *Router) buildJoinCommands(ctx context.Context, addr, token, caFingerprint, nodeName string, mesh bool, domain joinDomain) joinCommands {
	env := []string{"APP_CONTROL_PLANE_ADDR=" + addr, "APP_JOIN_TOKEN=" + token}
	if caFingerprint != "" {
		env = append(env, "APP_CA_FINGERPRINT="+caFingerprint)
	}
	if nodeName != "" {
		env = append(env, "APP_NODE_NAME="+nodeName)
	}
	agent := rt.brand.AgentName()
	// Pin after the mirror prefix, same order as SSH provisioning.
	image := registrypin.PinAgent(registrymirror.Apply(sshProvisionAgentImage(agent), rt.registryMirrorPrefix(ctx)), agent)
	dataDir := "/var/lib/" + agent + "-data"
	env = append(env, "APP_AGENT_IDENTITY_FILE="+dataDir+"/identity.json")
	if mesh {
		env = append(env, "APP_MESH_ENABLED=1")
	}
	env = append(env, domain.env()...)

	docker := []string{"docker run -d --restart unless-stopped --name " + agent, "--user 0:0 --network host",
		"-v /var/run/docker.sock:/var/run/docker.sock", "-v " + dataDir + ":" + dataDir}
	if mesh {
		docker = append(docker, "--cap-add NET_ADMIN --device /dev/net/tun")
	}
	for _, e := range env {
		docker = append(docker, "-e "+e)
	}
	docker = append(docker, image)

	// The agent auto-detects /run/podman/podman.sock, so no socket env is needed.
	podman := []string{"sudo podman run -d --restart unless-stopped --name " + agent, "--user 0:0 --network host",
		"--security-opt label=disable", "-v /run/podman/podman.sock:/run/podman/podman.sock", "-v " + dataDir + ":" + dataDir}
	if mesh {
		podman = append(podman, "--cap-add NET_ADMIN --device /dev/net/tun")
	}
	for _, e := range env {
		podman = append(podman, "-e "+e)
	}
	podman = append(podman, image)

	out := joinCommands{
		Docker: strings.Join(docker, " "),
		Podman: strings.Join(podman, " "),
		Binary: "sudo " + strings.Join(env, " ") + " " + agent,
	}
	if nodeName != "" && caFingerprint != "" {
		if ci, err := provision.RenderCloudInit(provision.CloudInitParams{
			ControlPlaneAddr: addr, JoinToken: token, CAFingerprint: caFingerprint, NodeName: nodeName,
			AgentName: agent, DisplayName: rt.brand.Name, AgentVersion: version.Version, MeshEnabled: mesh,
			RegistryMirrorPrefix: rt.registryMirrorPrefix(ctx), MirrorFallbacks: rt.registryMirrorFallbacks(ctx),
		}); err == nil {
			out.CloudInit = ci
		}
	}
	if experimental.Enabled(experimental.MacOSAgent) {
		// No sudo and no container-only env: the macOS agent runs as the user.
		out.MacOS = "brew install glincker/tap/" + agent + "\n" + strings.Join(macOSEnv(addr, token, caFingerprint, nodeName), " ") + " " + agent
	}
	return out
}
