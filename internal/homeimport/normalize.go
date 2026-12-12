package homeimport

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/bindmount"
	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/spec"
)

var nonVolumeRe = regexp.MustCompile(`[^a-z0-9_-]+`)

// work holds one app folder while it is read, mapped and reported.
type work struct {
	kind Kind
	root string
	dir  string
	opt  Options
	// shared maps an Umbrel app id to the variables its exports.sh sets.
	shared map[string]map[string]string

	top   map[string]any
	vars  map[string]string
	roots []string

	id, title, main string
	webPort         int
	deps            []string
	warns           []Warning
	missing         map[string]bool
	// assumed holds defaults used only when nothing else sets the name.
	assumed     map[string]string
	assumedUsed map[string]bool
	// volNames maps an app data path to the managed volume that replaces it.
	volNames map[string]string
	volUsed  map[string]bool
}

// validateHostPath is a variable so tests can prove which paths are policed.
var validateHostPath = bindmount.ValidateHostPath

func newWork(kind Kind, root, dir string, opt Options) *work {
	// ref: c427ac14fca2
	w := &work{kind: kind, root: root, dir: dir, opt: opt, vars: map[string]string{}, missing: map[string]bool{}, assumed: map[string]string{}, assumedUsed: map[string]bool{}, volNames: map[string]string{}, volUsed: map[string]bool{}}
	w.id = filepath.Base(dir)
	if kind == CasaOS {
		w.roots = append(w.roots, "/DATA")
	}
	w.roots = append(w.roots, opt.DataRoots...)
	return w
}

func (w *work) warn(code, subject, msg string, blocker bool) {
	w.warns = append(w.warns, Warning{Code: code, Subject: subject, Message: msg, Blocker: blocker})
}

func (w *work) lookup(name string) (string, bool) {
	if v, ok := w.opt.Env[name]; ok {
		return v, true
	}
	if v, ok := w.vars[name]; ok {
		return v, true
	}
	if v, ok := w.assumed[name]; ok {
		w.assumedUsed[name] = true
		return v, true
	}
	return "", false
}

func (w *work) expandAll(v any) any {
	switch t := v.(type) {
	case string:
		return expand(t, w.lookup, func(n string) { w.missing[n] = true })
	case []any:
		for i := range t {
			t[i] = w.expandAll(t[i])
		}
		return t
	case map[string]any:
		for k, x := range t {
			t[k] = w.expandAll(x)
		}
		return t
	}
	return v
}

// build reads the folder and returns its report.
func (w *work) build() AppReport {
	app := AppReport{Services: []ServiceReport{}, Warnings: []Warning{}, Missing: []string{}, Dir: w.relDir()}
	data, err := readInside(w.root, filepath.Join(w.dir, composeIn(w.dir)), w.opt.MaxFileBytes)
	if err == nil {
		err = yaml.Unmarshal(data, &w.top)
	}
	if err != nil || w.top == nil {
		w.warn("compose_invalid", "", "the compose file cannot be read: "+firstLine(err), true)
		return w.finish(app)
	}
	switch w.kind {
	case CasaOS:
		w.prepCasaOS()
	case Umbrel:
		w.prepUmbrel()
	}
	services, _ := w.top["services"].(map[string]any)
	if len(services) == 0 {
		w.warn("no_services", "", "the compose file has no services", true)
		return w.finish(app)
	}
	w.expandAll(w.top)
	w.carryWebPort(services)
	names := make([]string, 0, len(services))
	for n := range services {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		svc, ok := services[n].(map[string]any)
		if !ok {
			continue
		}
		app.Services = append(app.Services, w.service(n, svc))
	}
	w.cleanTop(services)
	w.declareVolumes()
	if out, merr := yaml.Marshal(w.top); merr == nil {
		app.body = out
	}
	return w.finish(app)
}

func firstLine(err error) string {
	if err == nil {
		return "empty document"
	}
	return strings.SplitN(err.Error(), "\n", 2)[0]
}

func (w *work) relDir() string {
	if rel, err := filepath.Rel(w.root, w.dir); err == nil && rel != "." {
		return filepath.ToSlash(rel)
	}
	return filepath.Base(w.dir)
}

func (w *work) finish(app AppReport) AppReport {
	app.ID, app.Title, app.MainService, app.WebPort = w.id, w.title, w.main, w.webPort
	app.Name = sanitizeName(w.id)
	for n := range w.assumedUsed {
		w.warn("assumed_value", n, n+" is set by the source platform at runtime; assumed "+w.assumed[n]+", override with --env "+n+"=VALUE", false)
	}
	for n := range w.missing {
		app.Missing = append(app.Missing, n)
	}
	sort.Strings(app.Missing)
	for _, n := range app.Missing {
		w.warn("missing_value", n, n+" is set by the source platform at runtime; pass a value with --env "+n+"=VALUE", true)
	}
	for _, s := range app.Services {
		if s.Name == w.main || (app.Image == "" && s.Image != "") {
			app.Image = s.Image
		}
	}
	if len(app.Services) > 0 && app.Image == "" {
		w.warn("no_image", "", "no service has an image", true)
	}
	for _, x := range w.warns {
		if x.Blocker {
			app.Blocked = true
		}
		if x.Code == "needs_root" {
			app.NeedsRoot = true
		}
	}
	if app.Blocked {
		app.body = nil
	}
	app.Warnings = append(app.Warnings, w.warns...)
	return app
}

// dropKeys are grants a move never carries over: they would widen what the
// container may do on the host.
var dropKeys = []struct{ key, why string }{
	{"privileged", "privileged mode is not applied"},
	{"cap_add", "extra Linux capabilities are not applied"},
	{"devices", "host device passthrough is not applied"},
	{"device_cgroup_rules", "device rules are not applied"},
	{"pid", "sharing the host process namespace is not applied"},
	{"ipc", "sharing the host IPC namespace is not applied"},
	{"userns_mode", "user namespace overrides are not applied"},
	{"cgroup_parent", "cgroup overrides are not applied"},
	{"security_opt", "custom security options are not applied"},
	{"sysctls", "kernel parameter overrides are not applied"},
	{"runtime", "a custom container runtime is not applied"},
	{"env_file", "env files are not read; pass each variable with --env"},
}

func (w *work) service(name string, svc map[string]any) ServiceReport {
	rep := ServiceReport{Name: name, Ports: []PortReport{}, Volumes: []VolumeReport{}, Env: []EnvReport{}}
	for k := range svc {
		if strings.HasPrefix(k, "x-") {
			delete(svc, k)
		}
	}
	for _, d := range dropKeys {
		if _, ok := svc[d.key]; ok {
			delete(svc, d.key)
			w.warn("not_applied", name+"."+d.key, name+": "+d.why, false)
		}
	}
	if mode, ok := svc["network_mode"].(string); ok {
		delete(svc, "network_mode")
		w.warn("not_applied", name+".network_mode", name+": network_mode "+mode+" is not applied; publish the ports the app needs", false)
	}
	w.dropGPU(name, svc)
	if _, ok := svc["build"]; ok {
		w.warn("build_context", name, name+" builds from a local context; build and push an image first", true)
	}
	img, _ := svc["image"].(string)
	rep.Image = img
	if img == "" {
		w.warn("no_image", name, name+" has no image", true)
	}
	w.normalizeRestart(name, svc)
	rep.Ports = w.ports(name, svc)
	rep.Volumes = w.volumes(name, svc)
	rep.Env = w.env(svc)
	return rep
}

// normalizeRestart maps restart: no and on-failure to unless-stopped, because the
// controller treats both as a one-shot job and parks the app after a restart.
// A service stays a job only when it has no ports or healthcheck and another
// service waits for it to complete.
func (w *work) normalizeRestart(name string, svc map[string]any) {
	raw, ok := svc["restart"]
	if !ok {
		return
	}
	policy := strings.ToLower(strings.TrimSpace(fmt.Sprint(raw)))
	if b, isBool := raw.(bool); isBool && !b {
		policy = "no"
	}
	if !spec.IsRunToCompletionRestart(policy) || w.clearlyJob(name, svc) {
		return
	}
	svc["restart"] = spec.RestartPolicyUnlessStopped
	w.warn("restart_normalized", name+".restart", name+": restart "+policy+" is changed to unless-stopped so the app keeps running", false)
}

func (w *work) clearlyJob(name string, svc map[string]any) bool {
	if len(asList(svc["ports"])) > 0 || svc["healthcheck"] != nil {
		return false
	}
	services, _ := w.top["services"].(map[string]any)
	for other, o := range services {
		osvc, _ := o.(map[string]any)
		deps, _ := osvc["depends_on"].(map[string]any)
		if other == name || deps == nil {
			continue
		}
		if d, _ := deps[name].(map[string]any); d != nil && d["condition"] == "service_completed_successfully" {
			return true
		}
	}
	return false
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func (w *work) dropGPU(name string, svc map[string]any) {
	deploy, _ := svc["deploy"].(map[string]any)
	res, _ := deploy["resources"].(map[string]any)
	rsv, _ := res["reservations"].(map[string]any)
	if _, ok := rsv["devices"]; ok {
		delete(rsv, "devices")
		w.warn("not_applied", name+".deploy.resources.reservations.devices", name+": GPU or device reservations are not applied", false)
	}
}

func (w *work) ports(name string, svc map[string]any) []PortReport {
	out := []PortReport{}
	list, _ := svc["ports"].([]any)
	for _, raw := range list {
		p, ok := parsePort(raw)
		if !ok {
			w.warn("port_unreadable", name, fmt.Sprintf("%s: port %v is a range or an unknown form and is not reported", name, raw), false)
			continue
		}
		out = append(out, p)
	}
	return out
}

func parsePort(raw any) (PortReport, bool) {
	switch t := raw.(type) {
	case int:
		return PortReport{Container: t, Protocol: "tcp"}, t > 0
	case string:
		spec, proto := t, "tcp"
		if i := strings.LastIndex(spec, "/"); i >= 0 {
			spec, proto = spec[:i], spec[i+1:]
		}
		parts := strings.Split(spec, ":")
		nums := make([]int, 0, 2)
		for _, p := range parts[max(0, len(parts)-2):] {
			n, err := strconv.Atoi(p)
			if err != nil {
				return PortReport{}, false
			}
			nums = append(nums, n)
		}
		if len(nums) == 1 {
			return PortReport{Container: nums[0], Protocol: proto}, true
		}
		return PortReport{Host: nums[0], Container: nums[1], Protocol: proto}, true
	case map[string]any:
		c, _ := asInt(t["target"])
		h, _ := asInt(t["published"])
		proto, _ := t["protocol"].(string)
		if proto == "" {
			proto = "tcp"
		}
		return PortReport{Host: h, Container: c, Protocol: proto}, c > 0
	}
	return PortReport{}, false
}

func asInt(v any) (int, bool) {
	switch t := v.(type) {
	case int:
		return t, true
	case string:
		n, err := strconv.Atoi(t)
		return n, err == nil
	}
	return 0, false
}

func (w *work) env(svc map[string]any) []EnvReport {
	out := []EnvReport{}
	add := func(k, v string, hasValue bool) {
		sens, _ := envredact.Classify(k, v, nil)
		e := EnvReport{Name: k, Secret: sens}
		if !sens && hasValue {
			e.Value = v
		}
		out = append(out, e)
	}
	switch t := svc["environment"].(type) {
	case map[string]any:
		for k, v := range t {
			add(k, fmt.Sprint(v), v != nil)
		}
	case []any:
		for _, item := range t {
			s := fmt.Sprint(item)
			if k, v, ok := strings.Cut(s, "="); ok {
				add(k, v, true)
			} else {
				add(s, "", false)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// volumes maps each mount, dropping any host path that is not allowed.
func (w *work) volumes(name string, svc map[string]any) []VolumeReport {
	out := []VolumeReport{}
	list, _ := svc["volumes"].([]any)
	kept := make([]any, 0, len(list))
	for _, raw := range list {
		src, dst, ro, long := splitVolume(raw)
		if dst == "" {
			kept = append(kept, raw)
			continue
		}
		if !isHostPath(src) {
			kind := "volume"
			if src == "" {
				kind = "anonymous"
			}
			out = append(out, VolumeReport{Kind: kind, Source: src, Target: dst, ReadOnly: ro, Attach: true, Reason: "created empty here; copy its data separately"})
			kept = append(kept, raw)
			continue
		}
		if vol, ok := w.appDataVolume(src); ok {
			out = append(out, VolumeReport{Kind: "volume", Source: vol, Target: dst, ReadOnly: ro, Attach: true, Reason: "app data at " + src + " becomes a managed volume, created empty here; copy its files in separately"})
			kept = append(kept, namedMount(vol, dst, raw, long))
			continue
		}
		resolved, reason := w.hostPath(src)
		v := VolumeReport{Kind: "bind", Source: src, Target: dst, ReadOnly: ro}
		if reason != "" {
			v.Reason = reason
			out = append(out, v)
			w.warn("volume_dropped", name+":"+dst, fmt.Sprintf("%s: %s is not attached (%s)", name, src, reason), false)
			continue
		}
		v.Source, v.Attach, v.NeedsRoot = resolved, true, true
		_, serr := os.Stat(resolved)
		v.Exists = serr == nil
		v.Reason = "host folder bind: applying it needs the root ability"
		w.warn("needs_root", name+":"+dst, fmt.Sprintf("%s: %s is a host folder bind, so applying needs a token with the root ability", name, resolved), false)
		out = append(out, v)
		if long != nil {
			long["source"] = resolved
			kept = append(kept, long)
		} else {
			kept = append(kept, rebuildShort(resolved, dst, raw))
		}
	}
	if len(list) > 0 {
		if len(kept) == 0 {
			delete(svc, "volumes")
		} else {
			svc["volumes"] = kept
		}
	}
	return out
}

func rebuildShort(resolved, dst string, raw any) string {
	s, _ := raw.(string)
	mode := ""
	if parts := strings.Split(s, ":"); len(parts) >= 3 {
		mode = ":" + parts[len(parts)-1]
	}
	return resolved + ":" + dst + mode
}

// splitVolume returns source, target and read only for a short or long mount.
func splitVolume(raw any) (src, dst string, ro bool, long map[string]any) {
	switch t := raw.(type) {
	case string:
		parts := strings.Split(t, ":")
		switch len(parts) {
		case 1:
			return "", parts[0], false, nil
		default:
			ro = len(parts) >= 3 && strings.Contains(parts[2], "ro")
			return parts[0], parts[1], ro, nil
		}
	case map[string]any:
		src, _ = t["source"].(string)
		dst, _ = t["target"].(string)
		ro, _ = t["read_only"].(bool)
		if typ, _ := t["type"].(string); typ == "bind" || (typ == "" && isHostPath(src)) {
			return src, dst, ro, t
		}
		return src, dst, ro, nil
	}
	return "", "", false, nil
}

func isHostPath(src string) bool {
	return strings.HasPrefix(src, "/") || strings.HasPrefix(src, "./") || strings.HasPrefix(src, "../") || strings.HasPrefix(src, "~")
}

// hostPath resolves a bind source and returns the resolved path, or the reason it
// stays out. Only the platform data root and operator roots pass; the folder
// being read is never a mount source.
func (w *work) hostPath(src string) (string, string) {
	if strings.HasPrefix(src, "~") {
		return "", "a home directory shorthand is not resolved"
	}
	p := src
	if !filepath.IsAbs(p) {
		p = filepath.Join(w.dir, p)
	}
	resolved := resolveExisting(filepath.Clean(p))
	if strings.HasSuffix(resolved, "docker.sock") || strings.HasSuffix(filepath.Clean(p), "docker.sock") {
		return "", "the Docker socket is never mounted"
	}
	if err := validateHostPath(resolved); err != nil {
		return "", "a protected or disallowed host path"
	}
	for _, r := range w.roots {
		if within(r, resolved) {
			return resolved, ""
		}
	}
	return "", "outside the allowed data folders; add its parent to " + EnvDataRoots + " to allow it"
}

// resolveExisting follows symlinks on the part of path that exists.
func resolveExisting(path string) string {
	rest := ""
	for p := path; p != "/" && p != "."; p = filepath.Dir(p) {
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(resolved, rest)
		}
		rest = filepath.Join(filepath.Base(p), rest)
	}
	return path
}

// cleanTop removes platform only top level keys and unused networks.
func (w *work) cleanTop(services map[string]any) {
	for k := range w.top {
		if strings.HasPrefix(k, "x-") || k == "name" || k == "version" {
			delete(w.top, k)
		}
	}
	for _, s := range services {
		if m, ok := s.(map[string]any); ok {
			if _, uses := m["networks"]; uses {
				return
			}
		}
	}
	delete(w.top, "networks")
}

// appDataVolume reports the managed volume name for a path that belongs to the
// app itself (its own data folder), so a non root token can apply it.
func (w *work) appDataVolume(src string) (string, bool) {
	if strings.HasPrefix(src, "~") {
		return "", false
	}
	p := src
	if !filepath.IsAbs(p) {
		p = filepath.Join(w.dir, p)
	}
	p = filepath.Clean(p)
	bases := []string{w.dir}
	if w.kind == CasaOS {
		bases = append(bases, "/DATA/AppData/"+w.id, "/DATA/AppData/"+filepath.Base(w.dir))
	}
	var base string
	for _, b := range bases {
		if within(b, p) {
			base = b
			break
		}
	}
	if base == "" {
		return "", false
	}
	if fi, err := os.Stat(resolveExisting(p)); err == nil && !fi.IsDir() {
		return "", false
	}
	if n, ok := w.volNames[p]; ok {
		return n, true
	}
	rel, _ := filepath.Rel(base, p)
	name := volumeName(rel)
	for i := 2; w.volUsed[name]; i++ {
		name = fmt.Sprintf("%s-%d", volumeName(rel), i)
	}
	w.volUsed[name] = true
	w.volNames[p] = name
	return name, true
}

func volumeName(rel string) string {
	if rel == "." || rel == "" {
		return "data"
	}
	n := strings.Trim(nonVolumeRe.ReplaceAllString(strings.ToLower(filepath.ToSlash(rel)), "-"), "-")
	if n == "" {
		return "data"
	}
	if len(n) > 40 {
		n = strings.TrimRight(n[:40], "-")
	}
	return n
}

// namedMount rewrites a bind mount as a mount of the managed volume.
func namedMount(vol, dst string, raw any, long map[string]any) any {
	if long != nil {
		long["type"], long["source"] = "volume", vol
		delete(long, "bind")
		return long
	}
	s, _ := raw.(string)
	mode := ""
	if parts := strings.Split(s, ":"); len(parts) >= 3 {
		mode = ":" + parts[len(parts)-1]
	}
	return vol + ":" + dst + mode
}

// declareVolumes lists the managed volumes at the top level, as compose expects.
func (w *work) declareVolumes() {
	if len(w.volUsed) == 0 {
		return
	}
	top, _ := w.top["volumes"].(map[string]any)
	if top == nil {
		top = map[string]any{}
	}
	for n := range w.volUsed {
		if _, ok := top[n]; !ok {
			top[n] = map[string]any{}
		}
	}
	w.top["volumes"] = top
}

// carryWebPort makes the web port the first tcp port of the main service, which
// is the port the default route serves.
func (w *work) carryWebPort(services map[string]any) {
	name := w.main
	if _, ok := services[name]; !ok {
		name = ""
		if len(services) == 1 {
			for n := range services {
				name = n
			}
		}
	}
	svc, _ := services[name].(map[string]any)
	if svc == nil {
		if w.webPort > 0 {
			w.warn("web_port_unrouted", "", "the main service is unknown, so the web port is not set on a service; set it after the move", false)
		}
		return
	}
	w.main = name
	list, _ := svc["ports"].([]any)
	cp := w.webPort
	if w.kind == CasaOS && cp > 0 {
		cp = w.containerFor(list, cp)
	} else if cp == 0 {
		cp = firstTCPContainer(list)
	}
	if cp <= 0 {
		return
	}
	w.webPort = cp
	front := make([]any, 0, len(list)+1)
	var rest []any
	moved := false
	for _, raw := range list {
		if p, ok := parsePort(raw); ok && !moved && p.Container == cp && p.Protocol != "udp" {
			front, moved = append(front, raw), true
			continue
		}
		rest = append(rest, raw)
	}
	if !moved {
		front = append(front, strconv.Itoa(cp))
	}
	svc["ports"] = append(front, rest...)
}

// containerFor maps the CasaOS port_map (the published port) to the container
// port, else falls back to the first tcp port, else the value itself.
func (w *work) containerFor(list []any, mapped int) int {
	for _, raw := range list {
		if p, ok := parsePort(raw); ok && p.Host == mapped && p.Protocol != "udp" {
			return p.Container
		}
	}
	for _, raw := range list {
		if p, ok := parsePort(raw); ok && p.Container == mapped && p.Protocol != "udp" {
			return mapped
		}
	}
	if cp := firstTCPContainer(list); cp > 0 {
		return cp
	}
	return mapped
}

func firstTCPContainer(list []any) int {
	for _, raw := range list {
		if p, ok := parsePort(raw); ok && p.Protocol != "udp" {
			return p.Container
		}
	}
	return 0
}
