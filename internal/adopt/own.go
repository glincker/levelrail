package adopt

import (
	"errors"
	"path"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
)

var (
	// ErrOwnStack marks the stack this control plane runs in.
	ErrOwnStack = errors.New("this stack runs the control plane itself, so it cannot be claimed, stopped or removed from here")
	// ErrMaybeOwnStack marks a stack that could be the control plane's own.
	ErrMaybeOwnStack = errors.New("this stack controls Docker and may run the control plane itself, so it cannot be claimed, stopped or removed from here")
)

// Own says which containers belong, or may belong, to the control plane's own stack.
type Own map[string]error

// FindOwn marks the stack self runs in. When self is in a container that is not on the
// list, every stack that can reach the Docker socket is a suspect.
func FindOwn(hosts []docker.HostContainer, self docker.Self) Own {
	own := Own{}
	mark := func(h docker.HostContainer, reason error) {
		for _, o := range hosts {
			if o.ID == h.ID || (h.ComposeProject != "" && o.ComposeProject == h.ComposeProject) {
				own[o.ID] = reason
			}
		}
	}
	if self.ID != "" {
		for _, h := range hosts {
			if strings.HasPrefix(h.ID, self.ID) {
				mark(h, ErrOwnStack)
				return own
			}
		}
	}
	if !self.InContainer {
		return own
	}
	for _, h := range hosts {
		if reachesDockerSocket(h) {
			mark(h, ErrMaybeOwnStack)
		}
	}
	return own
}

// reachesDockerSocket also counts a mount of the socket's directory or of the whole host.
func reachesDockerSocket(h docker.HostContainer) bool {
	return usesDockerSocket(h) || slices.ContainsFunc(h.Mounts, func(m docker.HostMount) bool {
		return strings.HasSuffix(m.Target, dockerSocket) || slices.Contains([]string{"/", "/run", "/var/run"}, path.Clean(m.Source))
	})
}

// Refuse returns why a stack must be left alone, or nil.
func (o Own) Refuse(containers []Container) error {
	for _, c := range containers {
		if err := o[c.ID]; err != nil {
			return err
		}
	}
	return nil
}

// Hide drops the control plane's own stack from a discovery report.
func (o Own) Hide(rep Report) Report {
	rep.Candidates = slices.DeleteFunc(rep.Candidates, func(c Candidate) bool {
		return errors.Is(o.Refuse(c.Containers), ErrOwnStack)
	})
	return rep
}

// Skip moves refused stacks of a plan to its skipped list.
func (o Own) Skip(p InPlacePlan) InPlacePlan {
	kept := []Record{}
	for _, r := range p.Records {
		if err := o.Refuse(r.Containers); err != nil {
			p.Skipped = append(p.Skipped, Note{Code: "control_plane", Subject: r.Name, Message: err.Error()})
			continue
		}
		kept = append(kept, r)
	}
	p.Records = kept
	return p
}
