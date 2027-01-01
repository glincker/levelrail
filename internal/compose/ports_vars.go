package compose

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// parseOrDefer reads a short form port. One holding variables takes its defaults now and is read
// again once the variables are known (see resolvePorts).
func (p *Port) parseOrDefer(raw string) error {
	// ref: 6622b4fee27a
	if !strings.Contains(raw, "$") {
		return p.parsePortShortForm(raw)
	}
	var byDefault Port
	if expanded, err := interpolateValue(raw, nil, func(string) {}); err == nil {
		if byDefault.parsePortShortForm(unescapeDollar(expanded)) != nil {
			byDefault = Port{}
		}
	}
	*p = byDefault
	p.written = raw
	return nil
}

// ResolvePorts fills ${VAR} forms in every ports: entry from InterpVars. ResolveMagicVars does the
// same; call this first when the ports are read before it. Errors quote the file, never a value.
func (f *File) ResolvePorts() error {
	for _, key := range sortedServiceNames(f) {
		svc := f.Services[key]
		changed, err := resolvePorts(f, key, &svc)
		if err != nil {
			return err
		}
		if changed {
			f.Services[key] = svc
		}
	}
	return nil
}

func resolvePorts(f *File, svcKey string, svc *Service) (bool, error) {
	var ports []Port
	for i, p := range svc.Ports {
		if p.written == "" {
			continue
		}
		location := fmt.Sprintf("ports[%d]", i)
		value, err := f.fill(FieldRef{Service: svcKey, Field: FieldPorts, Key: strconv.Itoa(i)}, location, p.written)
		if err != nil {
			return false, err
		}
		var resolved Port
		if resolved.parsePortShortForm(unescapeDollar(value)) != nil {
			return false, fmt.Errorf("service %q: %s: %q does not resolve to a port, set its variables or add a default such as ${PORT:-8080}", svcKey, location, p.written)
		}
		if ports == nil {
			ports = slices.Clone(svc.Ports)
		}
		ports[i] = resolved
	}
	if ports == nil {
		return false, nil
	}
	svc.Ports = ports
	return true, nil
}

// unresolvedPort returns the first entry still waiting for a variable with no usable default.
func unresolvedPort(ports []Port) (string, bool) {
	for _, p := range ports {
		if p.written != "" && p.ContainerPort == 0 {
			return p.written, true
		}
	}
	return "", false
}
