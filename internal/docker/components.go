package docker

import (
	"context"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
	dockerclient "github.com/moby/moby/client"
)

// Podman reports the full `runc --version` output as the component version.
var runcVersionRE = lazyre.New(`runc version (\S+)`)

// RuncComponent finds runc, or names the other OCI runtime the engine reports.
func RuncComponent(comps []EngineComponent) (ver string, found bool, other string) {
	for _, c := range comps {
		name := strings.ToLower(c.Name)
		switch {
		case name == "runc" || name == "oci runtime (runc)":
			if m := runcVersionRE.FindStringSubmatch(c.Version); m != nil {
				return m[1], true, ""
			}
			return c.Version, true, ""
		case strings.HasPrefix(name, "oci runtime ("):
			other = strings.TrimSuffix(strings.TrimPrefix(name, "oci runtime ("), ")")
		}
	}
	return "", false, other
}

// ContainerdVersion is empty when the engine lists no containerd.
func ContainerdVersion(comps []EngineComponent) string {
	for _, c := range comps {
		if strings.EqualFold(c.Name, "containerd") {
			return c.Version
		}
	}
	return ""
}

// AdvisoryTarget is the engine name and OS string a runtime version is judged
// against; desktop runtimes are named in the OS so they get no host command.
func AdvisoryTarget(kind RuntimeKind, osName string) (engine, os string) {
	switch kind {
	case RuntimeKindPodman:
		return "podman", osName
	case RuntimeKindDockerDesktop, RuntimeKindOrbStack, RuntimeKindRancherDesktop:
		return "docker", strings.ReplaceAll(string(kind), "-", " ") + " " + osName
	}
	return "docker", osName
}

// EngineComponent is one part of the engine as /version lists it.
type EngineComponent struct {
	Name    string
	Version string
}

// EngineComponents lists the engine's parts (runc among them) and the
// operating system it runs on.
func (c *Client) EngineComponents(ctx context.Context) ([]EngineComponent, string, error) {
	// ref: 15fb63b9f66c
	v, err := c.cli.ServerVersion(ctx, dockerclient.ServerVersionOptions{})
	if err != nil {
		return nil, "", fmt.Errorf("docker: engine components: %w", err)
	}
	out := make([]EngineComponent, 0, len(v.Components))
	for _, comp := range v.Components {
		out = append(out, EngineComponent{Name: comp.Name, Version: comp.Version})
	}
	var osName string
	if info, err := c.daemonInfo(ctx); err == nil {
		osName = info.OperatingSystem
	}
	return out, osName, nil
}
