package catalog

import (
	_ "embed"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

//go:embed database_bindings.yaml
var databaseBindingsYAML []byte

// DatabaseBinding says how a template's bundled database service is replaced
// by a managed database.
type DatabaseBinding struct {
	Engine  string `yaml:"engine" json:"engine"`
	Version string `yaml:"version" json:"version"`
	// Service is the compose service the managed database replaces.
	Service string `yaml:"service" json:"service"`
	// Env maps an app service to its variables and the connection field each receives.
	Env map[string]map[string]string `yaml:"env" json:"env"`
}

var (
	bindingOnce sync.Once
	bindingData map[string]DatabaseBinding
)

// DatabaseBindings returns every binding, keyed by template id.
func DatabaseBindings() map[string]DatabaseBinding {
	// ref: e405d7b13411
	bindingOnce.Do(func() {
		if err := yaml.Unmarshal(databaseBindingsYAML, &bindingData); err != nil {
			panic(fmt.Errorf("catalog: database_bindings.yaml: %w", err))
		}
	})
	return bindingData
}

// DatabaseBindingFor returns the binding of template id, if it has one.
func DatabaseBindingFor(id string) (DatabaseBinding, bool) {
	b, ok := DatabaseBindings()[id]
	return b, ok
}

// Strip removes the bundled database service and the bound variables from a
// compose body. strict also requires the service and every variable to exist,
// which an install does; a redeploy of an already managed stack does not.
func (b DatabaseBinding) Strip(body []byte, strict bool) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("catalog: managed database: parse compose: %w", err)
	}
	if len(doc.Content) == 0 {
		return nil, fmt.Errorf("catalog: managed database: empty compose file")
	}
	services := mappingValue(doc.Content[0], "services")
	if services == nil {
		return nil, fmt.Errorf("catalog: managed database: compose file has no services")
	}
	db := mappingValue(services, b.Service)
	if db == nil && strict {
		return nil, fmt.Errorf("catalog: managed database: no %q service to replace", b.Service)
	}
	var dbVolumes []string
	if db != nil {
		dbVolumes = serviceVolumes(db)
		mappingDelete(services, b.Service)
	}
	found := map[string]bool{}
	used := map[string]bool{}
	for i := 0; i+1 < len(services.Content); i += 2 {
		name, svc := services.Content[i].Value, services.Content[i+1]
		dropDependency(svc, b.Service)
		for _, v := range dropEnv(svc, b.Env[name]) {
			found[name+"."+v] = true
		}
		for _, v := range serviceVolumes(svc) {
			used[v] = true
		}
		if ref := hostReference(svc, b.Service); ref != "" {
			return nil, fmt.Errorf("catalog: managed database: service %q still points at %q through %s", name, b.Service, ref)
		}
	}
	if strict {
		for svc, vars := range b.Env {
			for v := range vars {
				if !found[svc+"."+v] {
					return nil, fmt.Errorf("catalog: managed database: service %q has no variable %s", svc, v)
				}
			}
		}
	}
	if volumes := mappingValue(doc.Content[0], "volumes"); volumes != nil {
		for _, v := range dbVolumes {
			if !used[v] {
				mappingDelete(volumes, v)
			}
		}
		if len(volumes.Content) == 0 {
			mappingDelete(doc.Content[0], "volumes")
		}
	}
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return nil, fmt.Errorf("catalog: managed database: encode compose: %w", err)
	}
	return out, nil
}

func mappingValue(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func mappingDelete(n *yaml.Node, key string) bool {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			n.Content = slices.Delete(n.Content, i, i+2)
			return true
		}
	}
	return false
}

func dropDependency(svc *yaml.Node, dep string) {
	d := mappingValue(svc, "depends_on")
	if d == nil {
		return
	}
	if d.Kind == yaml.MappingNode {
		mappingDelete(d, dep)
	} else {
		d.Content = slices.DeleteFunc(d.Content, func(n *yaml.Node) bool { return n.Value == dep })
	}
	if len(d.Content) == 0 {
		mappingDelete(svc, "depends_on")
	}
}

// dropEnv removes the named variables from either environment form and returns those found.
func dropEnv(svc *yaml.Node, vars map[string]string) []string {
	env := mappingValue(svc, "environment")
	if env == nil || len(vars) == 0 {
		return nil
	}
	var dropped []string
	for v := range vars {
		if env.Kind == yaml.MappingNode {
			if mappingDelete(env, v) {
				dropped = append(dropped, v)
			}
			continue
		}
		before := len(env.Content)
		env.Content = slices.DeleteFunc(env.Content, func(n *yaml.Node) bool {
			k, _, _ := strings.Cut(n.Value, "=")
			return k == v
		})
		if len(env.Content) < before {
			dropped = append(dropped, v)
		}
	}
	if len(env.Content) == 0 {
		mappingDelete(svc, "environment")
	}
	return dropped
}

// serviceVolumes returns the named volumes a service mounts.
func serviceVolumes(svc *yaml.Node) []string {
	list := mappingValue(svc, "volumes")
	if list == nil {
		return nil
	}
	var out []string
	for _, n := range list.Content {
		src := ""
		if n.Kind == yaml.MappingNode {
			if s := mappingValue(n, "source"); s != nil {
				src = s.Value
			}
		} else {
			src, _, _ = strings.Cut(n.Value, ":")
		}
		if src != "" {
			out = append(out, src)
		}
	}
	return out
}

// hostReference names the variable that still addresses the removed service, or "".
func hostReference(svc *yaml.Node, host string) string {
	env := mappingValue(svc, "environment")
	if env == nil {
		return ""
	}
	address := regexp.MustCompile(`(@|//)` + regexp.QuoteMeta(host) + `([:/?]|$)|^` + regexp.QuoteMeta(host) + `:[0-9]+$`)
	check := func(k, v string) bool {
		upper := strings.ToUpper(k)
		return address.MatchString(v) || (v == host && (strings.Contains(upper, "HOST") || strings.Contains(upper, "ADDR")))
	}
	if env.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(env.Content); i += 2 {
			if check(env.Content[i].Value, env.Content[i+1].Value) {
				return env.Content[i].Value
			}
		}
		return ""
	}
	for _, n := range env.Content {
		k, v, _ := strings.Cut(n.Value, "=")
		if check(k, v) {
			return k
		}
	}
	return ""
}
