package spec

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Reserved process names; every other name under processes: is a worker.
const (
	ProcessWeb     = "web"
	ProcessRelease = "release"
)

const maxProcessName = 24

// Process is one entry under a service's processes:. All processes run the
// service's one built image with its env, secrets and volumes.
type Process struct {
	// Command is a plain argv list, never shell-interpreted.
	Command   []string   `yaml:"command,omitempty" json:"command,omitempty"`
	Replicas  *int       `yaml:"replicas,omitempty" json:"replicas,omitempty"`
	Resources *Resources `yaml:"resources,omitempty" json:"resources,omitempty"`
	// Timeout bounds the release command ("10m"); release only.
	Timeout string `yaml:"timeout,omitempty" json:"timeout,omitempty"`
}

// WorkerNames lists the non-reserved process names, sorted.
func WorkerNames(p map[string]Process) []string {
	// ref: 63d98da0f555
	var out []string
	for name := range p {
		if name != ProcessWeb && name != ProcessRelease {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func (svc *Service) validateProcesses(name string) error {
	if len(svc.Processes) == 0 {
		return nil
	}
	fail := func(format string, args ...any) error {
		return fmt.Errorf("spec: service %q: processes: "+format, append([]any{name}, args...)...)
	}
	// Fail closed: these modes have no safe meaning for extra process containers yet.
	switch {
	case svc.Build.Type == BuildStatic || svc.Build.Type == BuildCompose:
		return fail("not supported with build type %q", svc.Build.Type)
	case svc.Egress != nil:
		return fail("cannot be combined with egress, workers would not be restricted")
	case svc.Restart != "":
		return fail("cannot be combined with restart")
	}
	for proc, p := range svc.Processes {
		if !nameLike.MatchString(proc) || len(proc) > maxProcessName || strings.HasSuffix(proc, "-") {
			return fail("%q is not a valid process name", proc)
		}
		if p.Replicas != nil && *p.Replicas < 0 {
			return fail("%s: replicas cannot be negative", proc)
		}
		if p.Timeout != "" {
			if proc != ProcessRelease {
				return fail("%s: timeout is only valid on release", proc)
			}
			if d, err := time.ParseDuration(p.Timeout); err != nil || d <= 0 {
				return fail("release: timeout %q is not a positive duration", p.Timeout)
			}
		}
		switch proc {
		case ProcessWeb:
			if len(p.Command) > 0 && len(svc.Command) > 0 {
				return fail("web: command is also set on the service, set one")
			}
			if p.Replicas != nil && (svc.Replicas != 0 || *p.Replicas == 0) {
				return fail("web: replicas must be at least 1 and not also set on the service")
			}
			if p.Resources != nil && svc.Resources != nil {
				return fail("web: resources are also set on the service, set one")
			}
		case ProcessRelease:
			if len(p.Command) == 0 {
				return fail("release: command is required")
			}
			if p.Replicas != nil || p.Resources != nil {
				return fail("release: takes only command and timeout")
			}
		default:
			if len(p.Command) == 0 {
				return fail("%s: command is required", proc)
			}
			if r := p.Resources; r != nil {
				if r.SwapMemory != "" || r.CPUSet != "" {
					return fail("%s: resources take only memory and cpu", proc)
				}
				if r.Memory != "" {
					if _, err := ParseByteSize(strings.TrimSuffix(r.Memory, "i"), 1<<50); err != nil {
						return fail("%s: memory %q must look like 512Mi or 1Gi", proc, r.Memory)
					}
				}
			}
		}
	}
	return nil
}

// WithWebProcess folds processes.web into the service's own settings.
func (svc Service) WithWebProcess() Service {
	web, ok := svc.Processes[ProcessWeb]
	if !ok {
		return svc
	}
	if len(web.Command) > 0 {
		svc.Command = web.Command
	}
	if web.Replicas != nil {
		svc.Replicas = *web.Replicas
	}
	if web.Resources != nil {
		svc.Resources = web.Resources
	}
	return svc
}
