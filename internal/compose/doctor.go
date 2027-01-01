package compose

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Finding codes returned by Diagnose.
const (
	CodeNoServices        = "no_services"
	CodeBuild             = "build"
	CodeMissingImage      = "missing_image"
	CodeBindMount         = "bind_mount"
	CodeUnnamedVolume     = "unnamed_volume"
	CodeUnsupportedDeploy = "unsupported_deploy"
	CodeHostAccess        = "host_access"
)

// FixOption is one change a person can choose for a finding. None grants host access.
type FixOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Finding is one problem in a compose file. Messages never quote env values.
type Finding struct {
	Code     string      `json:"code"`
	Service  string      `json:"service,omitempty"`
	Message  string      `json:"message"`
	Blocking bool        `json:"blocking"`
	Fixes    []FixOption `json:"fixes,omitempty"`
}

// Report lists the findings of one file, ordered by service name.
type Report struct {
	Findings []Finding `json:"findings"`
}

var (
	fixUseImage    = FixOption{ID: "use_image", Label: "Use a prebuilt image"}
	fixFromGit     = FixOption{ID: "deploy_from_git", Label: "Deploy from a git repository so the image can be built"}
	fixAddImage    = FixOption{ID: "add_image", Label: "Add an image"}
	fixNamedVolume = FixOption{ID: "use_named_volume", Label: "Use a named volume"}
	fixRemoveMount = FixOption{ID: "remove_mount", Label: "Remove the mount"}
	fixRemoveKey   = FixOption{ID: "remove_key", Label: "Remove the setting"}
)

var errDoctorUnreadable = errors.New("compose: doctor: the file does not have a readable services block")

type doctorService map[string]yaml.Node

// Diagnose reads a compose file loosely, so it also explains files Parse rejects.
// Decode errors are replaced by a fixed one because yaml errors can quote values.
func Diagnose(data []byte) (Report, error) {
	// ref: 431380be1d4b
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return Report{}, errors.New("compose: doctor: the file is not valid YAML")
	}
	resolved, err := resolveExtends(data)
	if err != nil {
		return Report{}, errors.New("compose: doctor: extends could not be resolved")
	}
	var file struct {
		Services map[string]doctorService `yaml:"services"`
	}
	if err := yaml.Unmarshal(resolved, &file); err != nil {
		return Report{}, errDoctorUnreadable
	}

	var r Report
	if len(file.Services) == 0 {
		r.add(Finding{Code: CodeNoServices, Message: "the file declares no services", Blocking: true})
		return r, nil
	}
	names := make([]string, 0, len(file.Services))
	for name := range file.Services {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		svc := file.Services[name]
		r.checkImage(name, svc)
		r.checkVolumes(name, svc)
		r.checkDeploy(name, svc)
		r.checkHostAccess(name, svc)
	}
	return r, nil
}

func (r *Report) add(f Finding) { r.Findings = append(r.Findings, f) }

// value returns a service key's node with aliases followed, or nil when unset or null.
func (s doctorService) value(key string) *yaml.Node {
	n, ok := s[key]
	if !ok {
		return nil
	}
	p := derefNode(&n)
	if p.Tag == "!!null" {
		return nil
	}
	return p
}

func derefNode(n *yaml.Node) *yaml.Node {
	for n.Kind == yaml.AliasNode && n.Alias != nil {
		n = n.Alias
	}
	return n
}

func (r *Report) checkImage(name string, svc doctorService) {
	if svc.value("build") != nil {
		r.add(Finding{Code: CodeBuild, Service: name, Blocking: true,
			Message: "build: is not supported for a pasted file, which has no source to build from",
			Fixes:   []FixOption{fixUseImage, fixFromGit}})
		return
	}
	if img := svc.value("image"); img == nil || (img.Kind == yaml.ScalarNode && img.Value == "") {
		r.add(Finding{Code: CodeMissingImage, Service: name, Blocking: true,
			Message: "the service has no image", Fixes: []FixOption{fixAddImage}})
	}
}

func (r *Report) checkVolumes(name string, svc doctorService) {
	list := svc.value("volumes")
	if list == nil || list.Kind != yaml.SequenceNode {
		return
	}
	for i, item := range list.Content {
		source, target, kind := volumeParts(derefNode(item))
		where := fmt.Sprintf("volume %d", i+1)
		if target != "" && !strings.Contains(target, "$") {
			where = "the volume at " + target
		}
		switch {
		case kind == CodeUnnamedVolume:
			r.add(Finding{Code: CodeUnnamedVolume, Service: name, Blocking: true,
				Message: where + " has no name, so its data could not be kept between releases",
				Fixes:   []FixOption{fixNamedVolume, fixRemoveMount}})
		case kind != CodeBindMount:
		case isDockerSocket(source):
			r.add(Finding{Code: CodeHostAccess, Service: name, Blocking: true,
				Message: where + " mounts a container runtime socket, which gives the container root on the server",
				Fixes:   []FixOption{fixRemoveMount}})
		case !strings.HasPrefix(source, "/"):
			r.add(Finding{Code: CodeBindMount, Service: name, Blocking: true,
				Message: where + " mounts a relative host path, which has no folder to resolve against",
				Fixes:   []FixOption{fixNamedVolume, fixRemoveMount}})
		default:
			f := Finding{Code: CodeBindMount, Service: name,
				Message: where + " mounts a folder from the server, which ties the app to that server",
				Fixes:   []FixOption{fixNamedVolume, fixRemoveMount}}
			if validateBindMountHostPath(source) != nil {
				f.Blocking = true
				f.Message = where + " mounts a protected or disallowed server path"
			}
			r.add(f)
		}
	}
}

// volumeParts classifies one volumes: entry as a bind mount, an unnamed volume or neither.
func volumeParts(n *yaml.Node) (source, target, kind string) {
	switch n.Kind {
	case yaml.ScalarNode:
		parts := strings.SplitN(n.Value, ":", 3)
		if len(parts) < 2 {
			return "", n.Value, CodeUnnamedVolume
		}
		source, target = parts[0], parts[1]
	case yaml.MappingNode:
		var long rawLongVolume
		if n.Decode(&long) != nil {
			return "", "", ""
		}
		source, target = long.Source, long.Target
		switch long.Type {
		case "bind":
			return source, target, CodeBindMount
		case "", "volume":
		default:
			return source, target, ""
		}
	default:
		return "", "", ""
	}
	switch {
	case source == "":
		return source, target, CodeUnnamedVolume
	case strings.HasPrefix(source, "/"), strings.HasPrefix(source, "."), strings.HasPrefix(source, "~"):
		return source, target, CodeBindMount
	}
	return source, target, ""
}

func (r *Report) checkDeploy(name string, svc doctorService) {
	node := svc.value("deploy")
	if node == nil || node.Kind != yaml.MappingNode {
		return
	}
	var keys map[string]yaml.Node
	if node.Decode(&keys) != nil {
		return
	}
	var bad []string
	for key := range keys {
		if !deployAllowedKeys[key] {
			bad = append(bad, key)
		}
	}
	slices.Sort(bad)
	for _, key := range bad {
		r.add(Finding{Code: CodeUnsupportedDeploy, Service: name, Blocking: true,
			Message: "deploy." + key + " only has a meaning in a Swarm cluster and is not supported",
			Fixes:   []FixOption{fixRemoveKey}})
	}
}

// checkHostAccess mirrors validateHostAccess with no grants, without echoing values.
func (r *Report) checkHostAccess(name string, svc doctorService) {
	deny := func(msg string) {
		r.add(Finding{Code: CodeHostAccess, Service: name, Blocking: true, Message: msg, Fixes: []FixOption{fixRemoveKey}})
	}
	scalar := func(key string) string {
		if n := svc.value(key); n != nil && n.Kind == yaml.ScalarNode {
			return strings.ToLower(strings.TrimSpace(n.Value))
		}
		return ""
	}
	nonEmpty := func(key string) bool {
		n := svc.value(key)
		return n != nil && (n.Kind != yaml.SequenceNode || len(n.Content) > 0)
	}

	var privileged bool
	if n := svc.value("privileged"); n != nil && n.Decode(&privileged) == nil && privileged {
		deny("privileged: true removes the container's isolation from the server")
	}
	switch scalar("network_mode") {
	case "", "none", "bridge":
	case "host":
		deny("network_mode: host puts the container on the server's own network; publish a port or add a domain instead")
	default:
		deny("this network_mode is not supported; services already share the app network")
	}
	for _, key := range []string{"pid", "ipc", "uts", "userns_mode", "cgroup"} {
		if scalar(key) == "host" {
			deny(key + ": host shares a server namespace with the container")
		}
	}
	if nonEmpty("cap_add") {
		deny("cap_add gives the container extra kernel privileges")
	}
	if nonEmpty("devices") {
		deny("devices exposes server hardware to the container; use deploy.resources.reservations.devices for GPUs")
	}
	var opts []string
	if n := svc.value("security_opt"); n != nil && n.Decode(&opts) == nil && slices.ContainsFunc(opts, weakensSecurity) {
		deny("security_opt loosens the container's default protections")
	}
	if nonEmpty("volumes_from") {
		deny("volumes_from reads another container's mounts; declare a named volume on both services instead")
	}
}
