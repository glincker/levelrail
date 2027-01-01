package compose

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// NoticeLevel distinguishes a purely informational Notice from an
// operator-facing Warning about a semantic gap. Neither ever fails
// Validate: both describe compose keywords that parsed successfully but
// don't behave the way they would under real Docker Compose.
type NoticeLevel string

// The two NoticeLevel values Notices ever produces.
const (
	NoticeLevelNote    NoticeLevel = "note"
	NoticeLevelWarning NoticeLevel = "warning"
)

// Notice is one non-blocking observation about a parsed compose file.
type Notice struct {
	Level   NoticeLevel
	Message string
	// Service, Key and Alternative are set for an ignored-key warning.
	Service     string
	Key         string
	Alternative string
}

// Notices reports every non-blocking observation across f:
//
//   - restart: (NoticeLevelNote): an explicit "no" or "on-failure[:N]"
//     runs the service to completion (exit 0 is done, not restarted);
//     an unrecognized value (on-failure:abc too) is warned about and ignored.
//   - networks: (NoticeLevelWarning): every service stays on the app's one
//     shared network, so custom networks never isolate services here.
//   - depends_on: (NoticeLevelNote): parses into DependsOn and IS
//     enforced as start order; condition: service_healthy additionally
//     waits for the dependency's readiness condition.
//   - ports: (NoticeLevelWarning): tcp ports neither routed nor published.
func (f *File) Notices() []Notice {
	var notices []Notice
	for _, name := range sortedServiceNames(f) {
		svc := f.Services[name]
		// Notices can run before ResolveMagicVars, so restart is expanded here when that has not.
		restart, written := svc.Restart, svc.restartWritten
		if written == "" {
			written = restart
			if expanded, err := interpolateValue(restart, f.InterpVars, func(string) {}); err == nil {
				restart = unescapeDollar(expanded)
			}
		}
		if n, ok := restartNotice(name, restart, written); ok {
			notices = append(notices, n)
		}
		if n, ok := droppedPortsNotice(name, svc); ok {
			notices = append(notices, n)
		}
		notices = append(notices, f.bareEnvNotices(name)...)
		if keys := appliedRuntimeKeys(svc); len(keys) > 0 {
			notices = append(notices, Notice{Level: NoticeLevelNote, Service: name,
				Message: strings.Join(keys, ", ") + ": applied when the app runs on the local server, not on other nodes"})
		}
	}
	for _, name := range sortedServiceNames(f) {
		if f.dollarEscaped[name] {
			notices = append(notices, Notice{
				Level:   NoticeLevelNote,
				Message: "$$ is now unescaped to a literal $ like Docker Compose in command, entrypoint and healthcheck.test",
				Service: name,
			})
		}
	}
	notices = append(notices, append(f.undeclaredNetworkNotices(), f.networkNotices()...)...)
	if f.declaresDependsOn() {
		notices = append(notices, Notice{
			Level:   NoticeLevelNote,
			Message: "depends_on: is enforced as start order (a dependency's container must be running before its dependent is created); add condition: service_healthy to also wait for the dependency's readiness check",
		})
	}
	for _, s := range f.Sourced {
		notices = append(notices, Notice{Level: NoticeLevelNote, Service: s.Service, Message: s.prompt() + ": set it with variable " + s.Var})
	}
	for _, u := range f.Unsupported {
		notices = append(notices, Notice{Level: NoticeLevelWarning, Message: u.Message(), Service: u.Service, Key: u.Key, Alternative: u.Alternative})
	}
	return notices
}

func (f *File) declaresCustomNetworks() bool {
	if len(f.Networks) > 0 {
		return true
	}
	for _, name := range sortedServiceNames(f) {
		if len(f.Services[name].Networks) > 0 {
			return true
		}
	}
	return false
}

// declaresDependsOn reports a depends_on entry that only waits for start;
// a file that already uses condition: service_healthy everywhere needs no note.
func (f *File) declaresDependsOn() bool {
	for _, name := range sortedServiceNames(f) {
		svc := f.Services[name]
		if len(svc.DependsOn) > len(svc.DependsOnHealthy) {
			return true
		}
	}
	return false
}

// droppedPortsNotice names the tcp ports that are neither routed nor published.
func droppedPortsNotice(service string, svc Service) (Notice, bool) {
	// Ports chosen by the user are not dropped silently.
	if svc.chosen != nil {
		return Notice{}, false
	}
	plan, err := servicePorts(svc)
	if err != nil {
		return Notice{}, false
	}
	var dropped []string
	for _, p := range svc.Ports {
		port := strconv.Itoa(p.ContainerPort)
		if p.Protocol == spec.PortProtocolUDP || p.ContainerPort == plan.main ||
			slices.Contains(svc.PublishedTCP, p.ContainerPort) || slices.Contains(dropped, port) {
			continue
		}
		dropped = append(dropped, port)
	}
	if len(dropped) == 0 {
		return Notice{}, false
	}
	return Notice{Level: NoticeLevelWarning, Service: service, Message: fmt.Sprintf(
		"ports: only %d is routed, tcp %s is not published; list it under x-levelrail-published-ports to publish it",
		plan.main, strings.Join(dropped, ", "))}, true
}

// restartNotice explains what an explicit restart: value does here. always and
// unless-stopped match the platform's own keep-running default, so they need none.
func restartNotice(service, value, written string) (Notice, bool) {
	policy, err := spec.ParseRestartPolicy(value)
	switch {
	case err != nil:
		return Notice{Level: NoticeLevelWarning, Message: fmt.Sprintf("service %q: restart: %q is not a recognized policy and is ignored; the service is kept running like restart: always", service, written)}, true
	case policy == "" || policy == store.RestartPolicyAlways || policy == store.RestartPolicyUnlessStopped:
		return Notice{}, false
	case strings.HasPrefix(policy, store.RestartPolicyOnFailure+":"):
		return Notice{Level: NoticeLevelNote, Message: fmt.Sprintf("service %q: restart: %q runs it to completion: exit code 0 marks it done and it is not restarted; a nonzero exit is restarted with crash backoff (N is accepted and ignored, there is no retry cap)", service, written)}, true
	default:
		return Notice{Level: NoticeLevelNote, Message: fmt.Sprintf("service %q: restart: %q runs it to completion: exit code 0 marks it done and it is not restarted; a nonzero exit is restarted with crash backoff", service, written)}, true
	}
}
