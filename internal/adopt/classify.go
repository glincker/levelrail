package adopt

import (
	"fmt"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/lazyre"
)

const dockerSocket = "docker.sock"

var anonymousVolume = lazyre.New(`^[0-9a-f]{64}$`)

// engineByImage maps an image's last path segment to an engine; the name is the only evidence.
var engineByImage = map[string]string{
	"postgres": "postgres", "postgresql": "postgres", "postgis": "postgres", "pgvector": "postgres", "timescaledb": "postgres",
	"mysql": "mysql", "mariadb": "mariadb", "mongo": "mongodb", "mongodb": "mongodb",
	"redis": "redis", "valkey": "valkey", "keydb": "keydb", "dragonfly": "dragonfly",
	"clickhouse": "clickhouse", "clickhouse-server": "clickhouse",
	"meilisearch": "meilisearch", "qdrant": "qdrant", "typesense": "typesense", "memcached": "memcached",
}

func splitImage(ref string) (name, tag string, pinned bool) {
	// ref: 982ebcf3ba25
	ref, _, pinned = strings.Cut(ref, "@")
	last := ref[strings.LastIndex(ref, "/")+1:]
	name, tag, _ = strings.Cut(last, ":")
	return name, tag, pinned
}

// classify returns the kind of one container and, for unknown, why.
func classify(h docker.HostContainer) (Kind, string, []Note) {
	name, _, _ := splitImage(h.Image)
	if engine := engineByImage[name]; engine != "" && !strings.HasPrefix(h.Image, "sha256:") {
		return KindDatabase, engine, nil
	}
	var why []Note
	add := func(code, msg string) { why = append(why, Note{Code: code, Subject: h.Name, Message: msg}) }
	if h.Image == "" || strings.HasPrefix(h.Image, "sha256:") {
		add("image_id_only", "the image has no name, so its source cannot be determined")
	}
	if h.AutoRemove {
		add("one_off", "the container is removed when it stops, so it looks like a one-off run")
	}
	if usesDockerSocket(h) || h.Privileged {
		add("host_tool", "the container controls the host (Docker socket or privileged), so it may be infrastructure")
	}
	if len(h.Ports) == 0 {
		add("no_ports", "no port is exposed or published, so it cannot be told apart from a worker or a helper")
	}
	if len(why) > 0 {
		return KindUnknown, "", why
	}
	return KindApp, "", nil
}

func usesDockerSocket(h docker.HostContainer) bool {
	for _, m := range h.Mounts {
		if strings.HasSuffix(m.Source, dockerSocket) {
			return true
		}
	}
	return false
}

func toContainer(h docker.HostContainer) (Container, []Note) {
	kind, engine, why := classify(h)
	policy := h.RestartPolicy
	if policy == "" {
		policy = "no"
	}
	if policy == "on-failure" && h.RestartMaxRetries > 0 {
		policy = fmt.Sprintf("%s:%d", policy, h.RestartMaxRetries)
	}
	c := Container{
		ID: h.ID, Name: h.Name, Image: h.Image, State: h.State, Kind: kind, Engine: engine,
		Ports: []Port{}, Mounts: []Mount{}, Networks: append([]string{}, h.Networks...), NetworkMode: h.NetworkMode,
		RestartPolicy: policy, ComposeProject: h.ComposeProject, ComposeService: h.ComposeService, Env: []EnvName{},
	}
	for _, p := range h.Ports {
		c.Ports = append(c.Ports, Port(p))
	}
	for _, m := range h.Mounts {
		c.Mounts = append(c.Mounts, Mount(m))
	}
	for _, e := range h.Env {
		c.Env = append(c.Env, EnvName(e))
	}
	return c, why
}

// Build classifies the host's containers and previews each adoption. Managed ones are only counted.
func Build(hosts []docker.HostContainer) Report {
	rep := Report{Candidates: []Candidate{}}
	volumeUsers := map[string]int{}
	for _, h := range hosts {
		for _, m := range h.Mounts {
			if m.Type == "volume" {
				volumeUsers[m.Name]++
			}
		}
	}
	projects := map[string][]docker.HostContainer{}
	var units [][]docker.HostContainer
	for _, h := range hosts {
		switch {
		case h.ManagedBy != docker.ManagedNo:
			rep.Managed++
		case h.ComposeProject != "":
			projects[h.ComposeProject] = append(projects[h.ComposeProject], h)
		default:
			units = append(units, []docker.HostContainer{h})
		}
	}
	for _, members := range projects {
		units = append(units, members)
	}
	for _, u := range units {
		rep.Candidates = append(rep.Candidates, candidate(u, volumeUsers))
	}
	sort.Slice(rep.Candidates, func(i, j int) bool { return rep.Candidates[i].ID < rep.Candidates[j].ID })
	return rep
}

func candidate(members []docker.HostContainer, volumeUsers map[string]int) Candidate {
	first := members[0]
	c := Candidate{
		Containers: []Container{}, WouldCreate: []Resource{},
		CannotCarry: []Note{}, Risks: []Note{}, Unknowns: []Note{},
	}
	if first.ComposeProject != "" {
		c.ID, c.Name, c.Kind = "compose:"+first.ComposeProject, first.ComposeProject, KindCompose
		c.ComposeWorkingDir, c.ComposeFiles = first.ComposeWorkingDir, first.ComposeFiles
		c.WouldCreate = append(c.WouldCreate, Resource{Type: "compose_app", Name: first.ComposeProject})
		c.CannotCarry = append(c.CannotCarry, Note{Code: "compose_file", Subject: first.ComposeFiles,
			Message: "the compose file is not read; supply it yourself, and check it against the running containers"})
	}
	for _, h := range members {
		view, why := toContainer(h)
		c.Containers = append(c.Containers, view)
		c.Unknowns = append(c.Unknowns, why...)
		if first.ComposeProject == "" {
			c.ID, c.Name, c.Kind = "container:"+h.Name, h.Name, view.Kind
		}
		switch view.Kind {
		case KindApp:
			c.WouldCreate = append(c.WouldCreate, Resource{Type: "app", Name: h.Name, Image: h.Image})
		case KindDatabase:
			c.WouldCreate = append(c.WouldCreate, Resource{Type: "database", Name: h.Name, Image: h.Image, Engine: view.Engine})
		}
		c.CannotCarry = append(c.CannotCarry, cannotCarry(h, view)...)
		c.Risks = append(c.Risks, risks(h, view, volumeUsers)...)
	}
	c.Suggestion, c.SuggestionReason = suggest(c)
	return c
}

func cannotCarry(h docker.HostContainer, v Container) []Note {
	var out []Note
	add := func(code, subject, msg string) {
		out = append(out, Note{Code: code, Subject: subject, Message: h.Name + ": " + msg})
	}
	if len(h.Env) > 0 {
		add("env_values", h.Name, "environment values are not read; only names are listed and you supply the values")
	}
	if v.Kind == KindDatabase {
		add("database_data", h.Name, "database data, users and settings are not copied; use a dump and restore")
	}
	for _, m := range h.Mounts {
		switch {
		case strings.HasSuffix(m.Source, dockerSocket):
			add("docker_socket", m.Target, "access to the Docker socket is not carried over")
		case m.Type == "volume" && anonymousVolume.MatchString(m.Name):
			add("anonymous_volume", m.Target, "an anonymous volume is not attached or copied")
		case m.Type == "volume":
			add("named_volume", m.Name, "the volume's data is not moved or attached automatically")
		case m.Type == "bind":
			add("bind_mount", m.Source, "a host directory mount has to be recreated and its files are not copied")
		default:
			add("other_mount", m.Target, "a "+m.Type+" mount is not carried over")
		}
	}
	for _, p := range h.Ports {
		if p.HostPort != 0 && p.Protocol != "tcp" {
			add("non_tcp_port", fmt.Sprintf("%d/%s", p.HostPort, p.Protocol), "a published non-TCP port is not routed by the ingress")
		}
	}
	if h.Privileged {
		add("privileged", h.Name, "privileged mode is not carried over")
	}
	if len(h.CapAdd) > 0 {
		add("capabilities", strings.Join(h.CapAdd, ", "), "added Linux capabilities may not be allowed")
	}
	if h.Devices > 0 {
		add("devices", h.Name, "host device mappings are not carried over")
	}
	if h.NetworkMode == "host" || strings.HasPrefix(h.NetworkMode, "container:") {
		add("network_mode", h.NetworkMode, "this network mode is not carried over")
	}
	if h.PidMode == "host" {
		add("host_pid", h.Name, "the host process namespace is not carried over")
	}
	if h.HasHealthcheck {
		add("healthcheck", h.Name, "the container health check is not translated")
	}
	return out
}

func risks(h docker.HostContainer, v Container, volumeUsers map[string]int) []Note {
	var out []Note
	add := func(code, subject, msg string) {
		out = append(out, Note{Code: code, Subject: subject, Message: h.Name + ": " + msg})
	}
	seen := map[int]bool{}
	for _, p := range h.Ports {
		if p.HostPort != 0 && !seen[p.HostPort] {
			seen[p.HostPort] = true
			add("port_conflict", fmt.Sprint(p.HostPort), "the host port stays taken while this container runs")
		}
	}
	for _, m := range h.Mounts {
		if m.Type == "volume" && volumeUsers[m.Name] > 1 {
			add("shared_volume", m.Name, "another container uses the same volume")
		}
	}
	_, tag, pinned := splitImage(h.Image)
	if !pinned && (tag == "" || tag == "latest") {
		add("floating_tag", h.Image, "the image tag can move, so a new pull may not match what runs now")
	}
	if h.State != "running" {
		add("not_running", h.State, "the container is not running, so it could not be checked in operation")
	}
	if v.RestartPolicy == "no" {
		add("no_restart", h.Name, "it has no restart policy and will not come back after a reboot")
	}
	if h.OtherPlatform != "" {
		add("other_platform", h.OtherPlatform, "another tool appears to manage it and may recreate or remove it")
	}
	if v.Kind == KindDatabase {
		add("engine_guess", v.Engine, "the database engine is inferred from the image name only")
	}
	return out
}
