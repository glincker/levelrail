package homeimport

import (
	"fmt"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type umbrelManifest struct {
	ID           string   `yaml:"id"`
	Name         string   `yaml:"name"`
	Port         int      `yaml:"port"`
	Dependencies []string `yaml:"dependencies"`
}

func readUmbrelManifest(root, dir string, opt Options) (umbrelManifest, bool) {
	// ref: 9d37e91a98e8
	var m umbrelManifest
	data, err := readInside(root, filepath.Join(dir, "umbrel-app.yml"), opt.MaxFileBytes)
	if err != nil || yaml.Unmarshal(data, &m) != nil {
		return m, false
	}
	return m, true
}

// parseExports reads literal `export NAME=value` lines. Anything that would
// need a shell (substitution, commands) is skipped: the file is never run.
func parseExports(data []byte) (vars map[string]string, skipped int) {
	vars = map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		rest, ok := strings.CutPrefix(line, "export ")
		if !ok {
			continue
		}
		k, v, ok := strings.Cut(strings.TrimSpace(rest), "=")
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if !ok || k == "" || strings.ContainsAny(v, "$`(;|&") {
			skipped++
			continue
		}
		vars[k] = v
	}
	return vars, skipped
}

// readAllExports collects each app's literal exports, keyed by app id, so an
// app can read what the apps it depends on export.
func readAllExports(root string, dirs []string, opt Options) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, dir := range dirs {
		data, err := readInside(root, filepath.Join(dir, "exports.sh"), opt.MaxFileBytes)
		if err != nil {
			continue
		}
		id := filepath.Base(dir)
		if m, ok := readUmbrelManifest(root, dir, opt); ok && m.ID != "" {
			id = m.ID
		}
		out[id], _ = parseExports(data)
	}
	return out
}

// prepUmbrel reads umbrel-app.yml, sets the variables Umbrel provides, and
// removes the app_proxy service and static addresses, which only Umbrel uses.
func (w *work) prepUmbrel() {
	m, ok := readUmbrelManifest(w.root, w.dir, w.opt)
	if !ok {
		w.warn("no_metadata", "", "umbrel-app.yml is missing or unreadable: the app id and web port are guessed", false)
	}
	if m.ID != "" {
		w.id = m.ID
	}
	w.title, w.webPort, w.deps = m.Name, m.Port, m.Dependencies
	w.vars["APP_ID"] = w.id
	w.vars["APP_DATA_DIR"] = w.dir
	if filepath.Base(w.root) == "app-data" {
		w.vars["UMBREL_ROOT"] = filepath.Dir(w.root)
	}
	for _, id := range append([]string{w.id}, w.deps...) {
		for k, v := range w.shared[id] {
			if _, set := w.vars[k]; !set {
				w.vars[k] = v
			}
		}
	}
	services, _ := w.top["services"].(map[string]any)
	w.dropProxy(services)
	for name, s := range services {
		svc, _ := s.(map[string]any)
		if nets, isMap := svc["networks"].(map[string]any); isMap && hasStaticIP(nets) {
			delete(svc, "networks")
			w.warn("not_applied", name+".networks", name+": a fixed network address is not applied", false)
		}
		dropDependsOn(svc, "app_proxy")
	}
}

func hasStaticIP(nets map[string]any) bool {
	for _, v := range nets {
		if cfg, ok := v.(map[string]any); ok {
			if _, has := cfg["ipv4_address"]; has {
				return true
			}
		}
	}
	return false
}

// dropProxy removes app_proxy and learns the main service and port from it.
func (w *work) dropProxy(services map[string]any) {
	proxy, ok := services["app_proxy"].(map[string]any)
	if !ok {
		return
	}
	delete(services, "app_proxy")
	env := map[string]string{}
	switch t := proxy["environment"].(type) {
	case map[string]any:
		for k, v := range t {
			env[k] = expand(strings.TrimSpace(toString(v)), w.lookup, func(string) {})
		}
	case []any:
		for _, item := range t {
			if k, v, ok := strings.Cut(toString(item), "="); ok {
				env[k] = expand(v, w.lookup, func(string) {})
			}
		}
	}
	host := strings.TrimSuffix(strings.TrimPrefix(env["APP_HOST"], w.id+"_"), "_1")
	if _, exists := services[host]; exists {
		w.main = host
	} else if _, exists := services[env["APP_HOST"]]; exists {
		w.main = env["APP_HOST"]
	}
	if n, ok := asInt(env["APP_PORT"]); ok && n > 0 {
		w.webPort = n
	}
	w.warn("not_applied", "app_proxy", "the app_proxy service is Umbrel's own login proxy and is not created; route a domain to the web port instead", false)
}

func toString(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func dropDependsOn(svc map[string]any, name string) {
	switch t := svc["depends_on"].(type) {
	case map[string]any:
		delete(t, name)
		if len(t) == 0 {
			delete(svc, "depends_on")
		}
	case []any:
		kept := make([]any, 0, len(t))
		for _, d := range t {
			if d != name {
				kept = append(kept, d)
			}
		}
		if len(kept) == 0 {
			delete(svc, "depends_on")
		} else {
			svc["depends_on"] = kept
		}
	}
}
