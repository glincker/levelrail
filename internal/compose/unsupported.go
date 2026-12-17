package compose

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// UnsupportedKey is one compose key that parsed but has no effect here.
// Service is empty for a top-level key; Key is dotted for nested keys.
type UnsupportedKey struct {
	Service     string
	Key         string
	Alternative string
}

// Message is the operator-facing sentence for a Notice.
func (u UnsupportedKey) Message() string {
	where := "top-level"
	if u.Service != "" {
		where = fmt.Sprintf("service %q", u.Service)
	}
	return fmt.Sprintf("%s: %s: is not supported and was ignored; %s", where, u.Key, u.Alternative)
}

const defaultAlternative = "remove it, or bake the setting into the image; it has no effect on how this service runs"

// alternatives names the documented replacement for the keys users paste most.
var alternatives = map[string]string{
	"extends":                              "only same-file extends: {service: name} is resolved; inline the keys from the other file",
	"env_file":                             "read only for git deploys (build.type: compose), from files inside the repository; for a pasted file move the values into environment: or the app's env vars",
	"container_name":                       "the custom name is not applied; containers are named <app>-<service> and other services reach this one by its service key, so use that as the hostname",
	"hostname":                             "services reach each other by service name; remove it",
	"expose":                               "internal-only ports need no declaration; add ports: for the one ingress should route to",
	"stop_signal":                          "the image's default stop signal is used; remove it",
	"tty":                                  "remove it; containers run without a TTY",
	"stdin_open":                           "remove it; containers run without stdin",
	"logging":                              "logs are collected by the platform; read them with the logs commands",
	"links":                                "services reach each other by service name; remove it",
	"external_links":                       "services reach each other by service name; remove it",
	"scale":                                "use deploy.replicas",
	"build":                                "declare a pre-built image: or use a git deploy with build.type: compose",
	"mem_reservation":                      "remove it; only a hard memory limit is applied",
	"memswap_limit":                        "set the app's swap limit in its resource settings",
	"cpu_shares":                           "remove it; CPU weight is not applied",
	"cpuset":                               "set the app's CPU pinning in its resource settings",
	"healthcheck.disable":                  "remove the healthcheck block instead, or set test: [\"NONE\"]",
	"depends_on.restart":                   "remove it; the reconciler restarts dependents on its own",
	"depends_on.required":                  "remove it; every listed dependency is required",
	"deploy.resources.reservations.cpus":   "remove it; only limits are applied",
	"deploy.resources.reservations.memory": "remove it; only limits are applied",
}

var (
	supportedOnce sync.Once
	supportedSvc  map[string]bool
)

// supportedServiceKeys derives the read keys from rawService's yaml tags, so a
// newly parsed field is supported without touching a second list.
func supportedServiceKeys() map[string]bool {
	supportedOnce.Do(func() {
		supportedSvc = map[string]bool{}
		collectTags(reflect.TypeOf(rawService{}), supportedSvc)
		collectTags(reflect.TypeOf(HostAccess{}), supportedSvc)
	})
	return supportedSvc
}

func collectTags(t reflect.Type, into map[string]bool) {
	for i := 0; i < t.NumField(); i++ {
		tag := t.Field(i).Tag.Get("yaml")
		name, _, _ := strings.Cut(tag, ",")
		if name != "" && name != "-" {
			into[name] = true
		}
	}
}

// SupportedServiceKeys lists every service key the parser reads, sorted.
func SupportedServiceKeys() []string {
	keys := make([]string, 0)
	for k := range supportedServiceKeys() {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

var supportedTopLevel = map[string]bool{
	"version": true, "services": true, "x-levelrail-domains": true,
	"networks": true, "secrets": true, "configs": true,
}

func alternativeFor(key string) string {
	if a, ok := alternatives[key]; ok {
		return a
	}
	return defaultAlternative
}

// findUnsupported walks the decoded document (anchors and merge keys already
// resolved) and reports every key the parser does not read. Extension fields
// (x-*) are skipped: the Compose spec defines them as ignorable.
func findUnsupported(data []byte) []UnsupportedKey {
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil
	}
	var out []UnsupportedKey
	for _, k := range sortedKeys(doc) {
		switch {
		case supportedTopLevel[k], strings.HasPrefix(k, "x-"):
		case k == "volumes":
			out = append(out, topLevelVolumes(doc[k])...)
		default:
			out = append(out, UnsupportedKey{Key: k, Alternative: alternativeFor("top." + k)})
		}
	}
	services, _ := doc["services"].(map[string]any)
	for _, name := range sortedKeys(services) {
		svc, _ := services[name].(map[string]any)
		out = append(out, serviceUnsupported(name, svc)...)
	}
	return out
}

func topLevelVolumes(v any) []UnsupportedKey {
	vols, _ := v.(map[string]any)
	var out []UnsupportedKey
	for _, name := range sortedKeys(vols) {
		if body, ok := vols[name].(map[string]any); ok && len(body) > 0 && !onlySharedMarker(body) {
			out = append(out, UnsupportedKey{
				Key:         "volumes." + name,
				Alternative: "volume options (driver, external, name) are ignored; named volumes are always created by the platform, scoped to the app",
			})
		}
	}
	return out
}

func serviceUnsupported(name string, svc map[string]any) []UnsupportedKey {
	supported := supportedServiceKeys()
	var out []UnsupportedKey
	add := func(key string) {
		out = append(out, UnsupportedKey{Service: name, Key: key, Alternative: alternativeFor(key)})
	}
	for _, k := range sortedKeys(svc) {
		switch {
		case !supported[k] && !strings.HasPrefix(k, "x-"):
			add(k)
		case k == "healthcheck":
			for _, sub := range subKeys(svc[k], "disable", "start_interval") {
				add("healthcheck." + sub)
			}
		case k == "depends_on":
			for _, sub := range nestedMapKeys(svc[k], "restart", "required") {
				add("depends_on." + sub)
			}
		case k == "ports":
			for _, sub := range listItemKeys(svc[k], "host_ip", "name", "app_protocol") {
				add("ports." + sub)
			}
		case k == "volumes":
			for _, sub := range listItemKeys(svc[k], "bind", "tmpfs", "consistency", "volume", "image") {
				add("volumes." + sub)
			}
		case k == "deploy":
			for _, sub := range deployUnsupported(svc[k]) {
				add(sub)
			}
		}
	}
	return out
}

// deployUnsupported covers the nested resources keys that Deploy.unsupported
// (top-level deploy subkeys, already rejected by Validate) cannot see.
func deployUnsupported(v any) []string {
	deploy, _ := v.(map[string]any)
	res, _ := deploy["resources"].(map[string]any)
	var out []string
	if limits, ok := res["limits"].(map[string]any); ok {
		for _, k := range sortedKeys(limits) {
			if k != "cpus" && k != "memory" {
				out = append(out, "deploy.resources.limits."+k)
			}
		}
	}
	if rsv, ok := res["reservations"].(map[string]any); ok {
		for _, k := range sortedKeys(rsv) {
			if k != "devices" {
				out = append(out, "deploy.resources.reservations."+k)
			}
		}
	}
	return out
}

func subKeys(v any, names ...string) []string {
	m, _ := v.(map[string]any)
	var out []string
	for _, n := range names {
		if _, ok := m[n]; ok {
			out = append(out, n)
		}
	}
	return out
}

// nestedMapKeys looks for names inside each value of a map of maps (depends_on long form).
func nestedMapKeys(v any, names ...string) []string {
	m, _ := v.(map[string]any)
	seen := map[string]bool{}
	for _, dep := range sortedKeys(m) {
		for _, n := range subKeys(m[dep], names...) {
			seen[n] = true
		}
	}
	return sortedSet(seen)
}

// listItemKeys looks for names inside each mapping entry of a list (long-form ports and volumes).
func listItemKeys(v any, names ...string) []string {
	list, _ := v.([]any)
	seen := map[string]bool{}
	for _, item := range list {
		for _, n := range subKeys(item, names...) {
			seen[n] = true
		}
	}
	return sortedSet(seen)
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedSet(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func onlySharedMarker(body map[string]any) bool {
	_, ok := body["x-levelrail-shared"]
	return ok && len(body) == 1
}

// ImportUnsupported is a compose feature an import cannot carry over.
type ImportUnsupported struct {
	Service     string `json:"service,omitempty"`
	Feature     string `json:"feature"`
	Reason      string `json:"reason"`
	Alternative string `json:"alternative,omitempty"`
}

var importUnsupportedKeys = []struct{ key, reason, alt string }{
	{"privileged", "privileged containers are not run", "grant only the specific capabilities the service needs"},
	{"cap_add", "extra Linux capabilities are not applied", "use an image that runs without added capabilities"},
	{"devices", "host device passthrough is not available", "run the service on a node that exposes the device, outside this import"},
	{"pid", "sharing the host process namespace is not allowed", "remove it, or run the service outside the stack"},
	{"ipc", "sharing the host IPC namespace is not allowed", "remove it, or set shm_size instead"},
	{"security_opt", "custom security options are not applied", "rely on the platform defaults"},
	{"sysctls", "kernel parameter overrides are not applied", "tune the host or use an image default"},
	{"env_file", "env files on disk are not read by a pasted stack", "pass the values with --env or add them as environment entries"},
	{"extends", "extends needs the referenced files", "inline the extended service"},
	{"network_mode", "this network mode is not supported", "publish the required ports and use the stack network"},
}

// ScanUnsupported lists what no import carries over. It reads the raw document, because the typed parser drops or
// rejects keys the import cannot honor.
func ScanUnsupported(data []byte) []ImportUnsupported {
	var doc map[string]any
	if yaml.Unmarshal(data, &doc) != nil {
		return nil
	}
	var out []ImportUnsupported
	for _, top := range []string{"secrets", "configs"} {
		if _, ok := doc[top]; ok {
			out = append(out, ImportUnsupported{Feature: top, Reason: "file based " + top + " are not read from a pasted stack", Alternative: "create Levelrail secrets and reference them as environment entries"})
		}
	}
	services, _ := doc["services"].(map[string]any)
	names := make([]string, 0, len(services))
	for n := range services {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		svc, _ := services[n].(map[string]any)
		for _, u := range importUnsupportedKeys {
			v, ok := svc[u.key]
			if !ok || (u.key == "privileged" && v != true) {
				continue
			}
			if u.key == "network_mode" && v != "host" {
				continue
			}
			out = append(out, ImportUnsupported{Service: n, Feature: u.key, Reason: u.reason, Alternative: u.alt})
		}
		if _, ok := svc["build"]; ok {
			out = append(out, ImportUnsupported{Service: n, Feature: "build", Reason: "a pasted stack has no source to build from", Alternative: "import the repository instead, or push the image and reference it"})
		}
	}
	return out
}
