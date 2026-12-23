package adopt

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/appexport"
	"github.com/glincker/levelrail/internal/docker"
)

// ErrNotAdoptable marks a candidate that cannot be taken over in place.
var ErrNotAdoptable = errors.New("adopt: candidate not adoptable in place")

// ErrAmbiguousName marks a name that fits more than one stack.
var ErrAmbiguousName = errors.New("adopt: name fits more than one stack, use one of the IDs")

// Record is what the control plane keeps for an adopted stack: the exact ports
// and mounts it saw, so a later check can prove nothing moved.
type Record struct {
	Name       string      `json:"name"`
	Containers []Container `json:"containers"`
}

// InPlacePlan is the dry run: what a real adopt would record. It changes nothing.
type InPlacePlan struct {
	Records []Record `json:"records"`
	Skipped []Note   `json:"skipped"`
}

// Host is the read-only view of the Docker host an in-place adopt needs.
type Host interface {
	List(ctx context.Context) ([]docker.HostContainer, error)
	// StartStamp changes whenever the container restarts (its start time and restart count).
	StartStamp(ctx context.Context, id string) (string, error)
}

// Store keeps adoption records; it never touches containers.
type Store interface {
	Put(ctx context.Context, r Record) error
}

// InPlaceResult is the outcome of a real adopt.
type InPlaceResult struct {
	Adopted          []string `json:"adopted"`
	Restarts         int      `json:"restarts"`
	PortsIdentical   bool     `json:"ports_identical"`
	VolumesIdentical bool     `json:"volumes_identical"`
}

// PlanInPlace turns a discovery report into the records a real adopt would write.
func PlanInPlace(rep Report) InPlacePlan {
	// ref: e45ef34e1a50
	p := InPlacePlan{Records: []Record{}, Skipped: []Note{}}
	for _, c := range rep.Candidates {
		if c.Kind == KindUnknown || len(c.Containers) == 0 {
			p.Skipped = append(p.Skipped, Note{Code: "not_adoptable", Subject: c.Name, Message: "unknown workload kind"})
			continue
		}
		p.Records = append(p.Records, Record{Name: c.Name, Containers: c.Containers})
	}
	return p
}

// PlanInPlaceFor plans only the stack a candidate ID, stack name or container name points at.
// Naming it is an explicit choice, so an unknown workload kind is recorded too. A name that
// fits several stacks is refused; an ID never is ambiguous.
func PlanInPlaceFor(rep Report, name string) (InPlacePlan, error) {
	p := InPlacePlan{Records: []Record{}, Skipped: []Note{}}
	var ids []string
	for _, c := range rep.Candidates {
		if len(c.Containers) == 0 {
			continue
		}
		rec := Record{Name: c.Name, Containers: c.Containers}
		if c.ID == name {
			p.Records = []Record{rec}
			return p, nil
		}
		match := c.Name == name
		for _, ct := range c.Containers {
			match = match || strings.TrimPrefix(ct.Name, "/") == name
		}
		if match {
			p.Records = append(p.Records, rec)
			ids = append(ids, c.ID)
		}
	}
	if len(ids) > 1 {
		return InPlacePlan{}, fmt.Errorf("%w: %s fits %s", ErrAmbiguousName, name, strings.Join(ids, ", "))
	}
	return p, nil
}

// ApplyInPlace records the plan and proves the host was left alone: no container
// restarted and every port and mount still matches what was recorded.
func ApplyInPlace(ctx context.Context, h Host, st Store, p InPlacePlan) (InPlaceResult, error) {
	res := InPlaceResult{Adopted: []string{}}
	before := map[string]string{}
	for _, r := range p.Records {
		for _, c := range r.Containers {
			s, err := h.StartStamp(ctx, c.ID)
			if err != nil {
				return res, fmt.Errorf("%w: %s: %w", ErrNotAdoptable, c.Name, err)
			}
			before[c.ID] = s
		}
	}
	for _, r := range p.Records {
		if err := st.Put(ctx, r); err != nil {
			return res, err
		}
		res.Adopted = append(res.Adopted, r.Name)
	}
	for id, was := range before {
		if now, err := h.StartStamp(ctx, id); err != nil || now != was {
			res.Restarts++
		}
	}
	hosts, err := h.List(ctx)
	if err != nil {
		return res, err
	}
	now := map[string]Container{}
	for _, c := range Build(hosts).Candidates {
		for _, ct := range c.Containers {
			now[ct.ID] = ct
		}
	}
	res.PortsIdentical, res.VolumesIdentical = true, true
	for _, r := range p.Records {
		for _, c := range r.Containers {
			cur := now[c.ID]
			if !reflect.DeepEqual(cur.Ports, c.Ports) {
				res.PortsIdentical = false
			}
			if !reflect.DeepEqual(cur.Mounts, c.Mounts) {
				res.VolumesIdentical = false
			}
		}
	}
	return res, nil
}

// MoveBack renders a plain compose export of an adopted stack, so leaving
// Levelrail needs nothing from it.
func MoveBack(r Record) ([]appexport.File, error) {
	in := appexport.Input{AppName: r.Name}
	for _, c := range r.Containers {
		key := c.Name
		if c.ComposeService != "" {
			key = c.ComposeService
		}
		s := appexport.Service{Key: strings.TrimPrefix(key, "/"), Image: c.Image, Restart: c.RestartPolicy}
		for _, p := range c.Ports {
			if p.HostPort != 0 {
				s.Ports = append(s.Ports, appexport.Port{HostPort: p.HostPort, ContainerPort: p.ContainerPort, Protocol: p.Protocol})
			}
		}
		for _, m := range c.Mounts {
			switch m.Type {
			case "volume":
				s.Volumes = append(s.Volumes, appexport.Volume{Name: m.Name, ContainerPath: m.Target})
			case "bind":
				s.BindMounts = append(s.BindMounts, appexport.BindMount{HostPath: m.Source, ContainerPath: m.Target, ReadOnly: m.ReadOnly})
			}
		}
		for _, e := range c.Env {
			if e.Secret {
				s.SecretEnv = append(s.SecretEnv, e.Name)
			}
		}
		sort.Strings(s.SecretEnv)
		in.Services = append(in.Services, s)
	}
	return appexport.Render(in)
}
