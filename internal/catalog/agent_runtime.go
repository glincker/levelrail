package catalog

import (
	"fmt"
	"regexp"
	"strings"
)

// AgentRuntime is the guardrail block for templates that run an AI agent
// runtime. The values are advice shown at install and checked by tests, they
// are not enforced by the manifest itself.
type AgentRuntime struct {
	// EgressMode is the egress mode the app should run in, allowlist for agent runtimes.
	EgressMode string `yaml:"egress_mode" json:"egress_mode"`
	// EgressAllow lists model provider hosts to start from, not an exhaustive set.
	EgressAllow []AgentEgressHost `yaml:"egress_allow" json:"egress_allow,omitempty"`
	// SecretsNote tells the installer to hand provider keys over by reference.
	SecretsNote string `yaml:"secrets_note" json:"secrets_note"`
	// MemoryLimitBytes is the hard container memory ceiling the compose file sets.
	MemoryLimitBytes int64 `yaml:"memory_limit_bytes" json:"memory_limit_bytes"`
}

// AgentEgressHost is one host and port the egress allowlist starts with.
type AgentEgressHost struct {
	Host string `yaml:"host" json:"host"`
	Port int    `yaml:"port" json:"port"`
}

var agentHostPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

func (m Manifest) validateAgentRuntime() []error {
	// ref: 39b5840459e3
	a := m.AgentRuntime
	if a == nil {
		return nil
	}
	var errs []error
	if a.EgressMode != "allowlist" {
		errs = append(errs, fmt.Errorf("agent_runtime.egress_mode must be allowlist"))
	}
	if len(a.EgressAllow) == 0 {
		errs = append(errs, fmt.Errorf("agent_runtime.egress_allow needs at least one host"))
	}
	for _, h := range a.EgressAllow {
		if !agentHostPattern.MatchString(h.Host) || strings.Contains(h.Host, "*") {
			errs = append(errs, fmt.Errorf("agent_runtime.egress_allow host %q must be a bare hostname", h.Host))
		}
		if h.Port <= 0 || h.Port > 65535 {
			errs = append(errs, fmt.Errorf("agent_runtime.egress_allow host %q has an invalid port", h.Host))
		}
	}
	if strings.TrimSpace(a.SecretsNote) == "" {
		errs = append(errs, fmt.Errorf("agent_runtime.secrets_note is required"))
	}
	if a.MemoryLimitBytes <= 0 {
		errs = append(errs, fmt.Errorf("agent_runtime.memory_limit_bytes must be positive"))
	}
	return errs
}
