package importplan

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/compose"
)

// Resource kinds a plan lists as "will be created".
const (
	ResourceApp      = "app"
	ResourceDatabase = "database"
	ResourceVolume   = "volume"
	ResourceDomain   = "domain"
)

// PlannedResource is one thing the import would create.
type PlannedResource struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"`
}

// Unsupported is a compose feature the import cannot carry over.
type Unsupported = compose.ImportUnsupported

// Conflict is a planned resource whose name is already taken.
type Conflict struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

var databaseImages = map[string]bool{
	"postgres": true, "mysql": true, "mariadb": true, "mongo": true, "redis": true,
	"valkey": true, "memcached": true, "clickhouse": true, "timescaledb": true,
}

var (
	hostRuleRe = regexp.MustCompile("Host\\(`([^`]+)`\\)")
	hostNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)
)

// enrichStack fills the resource, secret reference and unsupported lists of a
// compose plan. It only reads the document and never echoes a secret value.
func enrichStack(p *DeploymentPlan, data []byte) {
	f, err := compose.Parse(data)
	if err != nil {
		return
	}
	appName := p.SuggestedName
	if appName == "" {
		appName = "app"
	}
	p.Resources = append(p.Resources, PlannedResource{Kind: ResourceApp, Name: appName, Detail: serviceCount(len(f.Services))})
	names := make([]string, 0, len(f.Services))
	for n := range f.Services {
		names = append(names, n)
	}
	sort.Strings(names)
	seenVol, seenDomain := map[string]bool{}, map[string]bool{}
	for _, n := range names {
		s := f.Services[n]
		if s.Image != "" {
			if repo, _, _ := splitImage(s.Image); databaseImages[imageBaseName(repo)] {
				p.Resources = append(p.Resources, PlannedResource{Kind: ResourceDatabase, Name: n, Detail: "image " + s.Image})
			}
		}
		for _, v := range s.Volumes {
			if v.Name != "" && !seenVol[v.Name] {
				seenVol[v.Name] = true
				p.Resources = append(p.Resources, PlannedResource{Kind: ResourceVolume, Name: v.Name, Detail: "used by " + n})
			}
		}
		for _, h := range serviceDomains(s) {
			if !seenDomain[h] {
				seenDomain[h] = true
				p.Resources = append(p.Resources, PlannedResource{Kind: ResourceDomain, Name: h, Detail: "from " + n})
			}
		}
		for _, e := range p.serviceEnv(n) {
			if e.Secret {
				p.SecretRefs = append(p.SecretRefs, n+"/"+e.Key)
			}
		}
	}
	p.Unsupported = append(p.Unsupported, compose.ScanUnsupported(data)...)
}

func (p *DeploymentPlan) serviceEnv(name string) []EnvVar {
	for _, s := range p.Services {
		if s.Name == name {
			return s.Env
		}
	}
	return nil
}

func serviceCount(n int) string {
	if n == 1 {
		return "1 service"
	}
	return strconv.Itoa(n) + " services"
}

// serviceDomains reads reverse proxy Host rules from labels and VIRTUAL_HOST.
func serviceDomains(s compose.Service) []string {
	var out []string
	for _, v := range s.Labels {
		for _, m := range hostRuleRe.FindAllStringSubmatch(v, -1) {
			out = append(out, strings.ToLower(m[1]))
		}
	}
	if v, ok := s.Environment["VIRTUAL_HOST"]; ok {
		for _, h := range strings.Split(v, ",") {
			if h = strings.ToLower(strings.TrimSpace(h)); hostNameRe.MatchString(h) {
				out = append(out, h)
			}
		}
	}
	sort.Strings(out)
	return out
}

// MarkConflicts records planned resources whose name is already in use.
// existingApps holds app names the caller can see.
func (p *DeploymentPlan) MarkConflicts(existingApps map[string]bool) {
	for _, r := range p.Resources {
		if r.Kind == ResourceApp && existingApps[r.Name] {
			p.Conflicts = append(p.Conflicts, Conflict{Kind: r.Kind, Name: r.Name})
		}
	}
}
