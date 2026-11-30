package k8srelay

import (
	"bytes"
	"encoding/json"
	"mime"
	"strings"
)

const maxBodyDepth = 64

// parseStrict decodes one JSON document into generic values. Unlike
// encoding/json it refuses duplicate keys and keys that differ only by case,
// because the API server is case-sensitive and a lenient first pass would let
// a body show this check one value and the server another. Keys starting with
// "$" (strategic merge directives) are refused.
func parseStrict(body []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	v, err := parseValue(dec, 0)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err == nil || err.Error() != "EOF" {
		return nil, deny("body_invalid")
	}
	return v, nil
}

func parseValue(dec *json.Decoder, depth int) (any, error) {
	if depth > maxBodyDepth {
		return nil, deny("body_depth")
	}
	tok, err := dec.Token()
	if err != nil {
		return nil, deny("body_invalid")
	}
	d, ok := tok.(json.Delim)
	if !ok {
		return tok, nil
	}
	if d == '[' {
		arr := []any{}
		for dec.More() {
			v, err := parseValue(dec, depth+1)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		if _, err := dec.Token(); err != nil {
			return nil, deny("body_invalid")
		}
		return arr, nil
	}
	m := map[string]any{}
	seen := map[string]bool{}
	for dec.More() {
		kt, err := dec.Token()
		k, isStr := kt.(string)
		if err != nil || !isStr {
			return nil, deny("body_invalid")
		}
		if strings.HasPrefix(k, "$") {
			return nil, deny("body_directive")
		}
		folded := strings.ToLower(k)
		if seen[folded] {
			return nil, deny("body_duplicate_key")
		}
		seen[folded] = true
		v, err := parseValue(dec, depth+1)
		if err != nil {
			return nil, err
		}
		m[k] = v
	}
	if _, err := dec.Token(); err != nil {
		return nil, deny("body_invalid")
	}
	return m, nil
}

func keys(names ...string) map[string]bool {
	s := make(map[string]bool, len(names))
	for _, n := range names {
		s[n] = true
	}
	return s
}

// Allowlists: a field not named here is refused, so new or exotic PodSpec
// fields stay blocked until deliberately added.
var (
	deploySpecKeys = keys("replicas", "selector", "template", "strategy", "minReadySeconds", "revisionHistoryLimit", "progressDeadlineSeconds", "paused")
	podKeys        = keys("containers", "initContainers", "volumes", "restartPolicy", "terminationGracePeriodSeconds", "activeDeadlineSeconds", "dnsPolicy", "serviceAccountName", "serviceAccount", "automountServiceAccountToken", "imagePullSecrets", "securityContext", "nodeSelector", "enableServiceLinks", "hostname", "subdomain", "hostNetwork", "hostPID", "hostIPC")
	podCtxKeys     = keys("runAsNonRoot", "runAsUser", "runAsGroup", "fsGroup", "fsGroupChangePolicy", "supplementalGroups", "seccompProfile")
	containerKeys  = keys("name", "image", "imagePullPolicy", "command", "args", "workingDir", "ports", "env", "envFrom", "resources", "securityContext", "livenessProbe", "readinessProbe", "startupProbe", "volumeMounts", "terminationMessagePath", "terminationMessagePolicy")
	ctrCtxKeys     = keys("privileged", "allowPrivilegeEscalation", "runAsNonRoot", "runAsUser", "runAsGroup", "readOnlyRootFilesystem", "capabilities", "seccompProfile", "procMount")
	volumeKeys     = keys("name", "configMap", "emptyDir", "downwardAPI", "persistentVolumeClaim", "secret")
	// Keys whose removal by a merge patch (null) would loosen security.
	securityKeys = keys("securityContext", "runAsNonRoot", "runAsUser", "allowPrivilegeEscalation", "privileged", "capabilities", "seccompProfile", "readOnlyRootFilesystem", "automountServiceAccountToken", "serviceAccountName", "serviceAccount")
)

func asMap(v any) (map[string]any, bool) { m, ok := v.(map[string]any); return m, ok }

// ValidateBody checks a write body against the decision: content type, strict
// JSON shape, namespace and name consistency, and per-resource safety rules.
func (p *Policy) ValidateBody(d Decision, contentType string, body []byte) error {
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return deny("content_type")
	}
	switch mt {
	case "application/json", "application/merge-patch+json", "application/strategic-merge-patch+json":
	default:
		return deny("content_type")
	}
	v, err := parseStrict(bytes.TrimSpace(body))
	if err != nil {
		return err
	}
	root, ok := asMap(v)
	if !ok {
		return deny("body_invalid")
	}
	meta := map[string]any{}
	if mv, present := root["metadata"]; present && mv != nil {
		if meta, ok = asMap(mv); !ok {
			return deny("body_invalid")
		}
	}
	if ns, _ := meta["namespace"].(string); ns != "" && ns != d.Target.Namespace {
		return deny("body_namespace")
	}
	if name, _ := meta["name"].(string); d.Target.Name != "" && name != "" && name != d.Target.Name {
		return deny("body_name")
	}
	full := d.Method == "POST" || d.Method == "PUT"
	switch d.Target.Resource {
	case "deployments", "pods":
		return p.checkWorkload(d.Target.Resource, root, full)
	case "secrets":
		return p.checkSecret(root, meta)
	case "services":
		return p.checkService(root)
	case "ingresses":
		return p.checkIngress(meta)
	}
	return nil
}

func (p *Policy) secretAllowed(name any) bool {
	s, ok := name.(string)
	return ok && p.secrets[s]
}

func (p *Policy) checkWorkload(resource string, root map[string]any, full bool) error {
	specV, present := root["spec"]
	spec, ok := asMap(specV)
	if present && specV != nil && !ok {
		return deny("body_invalid")
	}
	if spec == nil {
		if full {
			return deny("pod_missing")
		}
		return nil
	}
	podV := any(spec)
	if resource == "deployments" {
		for k := range spec {
			if !deploySpecKeys[k] {
				return deny("body_field")
			}
		}
		tv, has := spec["template"]
		if !has || tv == nil {
			if full {
				return deny("pod_missing")
			}
			return nil
		}
		tm, ok := asMap(tv)
		if !ok {
			return deny("body_invalid")
		}
		for k := range tm {
			if k != "metadata" && k != "spec" {
				return deny("body_field")
			}
		}
		if podV, has = tm["spec"]; !has || podV == nil {
			if full {
				return deny("pod_missing")
			}
			return nil
		}
	}
	pm, ok := asMap(podV)
	if !ok {
		return deny("body_invalid")
	}
	return p.checkPodSpec(pm, full)
}

func (p *Policy) checkPodSpec(m map[string]any, full bool) error {
	lim := p.lim.Pod
	if _, has := m["ephemeralContainers"]; has {
		return deny("pod_ephemeral")
	}
	for k, v := range m {
		if !podKeys[k] {
			return deny("pod_field")
		}
		if v == nil && !full && securityKeys[k] {
			return deny("patch_null_security")
		}
	}
	for _, k := range []string{"hostNetwork", "hostPID", "hostIPC"} {
		if v, has := m[k]; has && v != nil {
			if b, ok := v.(bool); !ok || b {
				return deny("pod_host_namespace")
			}
		}
	}
	for _, k := range []string{"serviceAccountName", "serviceAccount"} {
		if v, has := m[k]; has && v != nil {
			if s, ok := v.(string); !ok || p.cfg.ServiceAccount == "" || s != p.cfg.ServiceAccount {
				return deny("pod_service_account")
			}
		}
	}
	auto, hasAuto := m["automountServiceAccountToken"].(bool)
	if hasAuto && auto && !p.cfg.AllowServiceAccountToken {
		return deny("pod_sa_token")
	}
	if full && !hasAuto && !p.cfg.AllowServiceAccountToken {
		return deny("pod_sa_token")
	}
	if v, has := m["imagePullSecrets"]; has && v != nil {
		list, ok := v.([]any)
		if !ok {
			return deny("body_invalid")
		}
		for _, e := range list {
			em, ok := asMap(e)
			if !ok || !p.secretAllowed(em["name"]) {
				return deny("pod_secret_ref")
			}
		}
	}
	podNonRoot := false
	if v, has := m["securityContext"]; has && v != nil {
		sc, ok := asMap(v)
		if !ok {
			return deny("body_invalid")
		}
		if err := p.checkSecCtx(sc, podCtxKeys, full); err != nil {
			return err
		}
		podNonRoot, _ = sc["runAsNonRoot"].(bool)
	}
	containers, err := listOf(m["containers"])
	if err != nil {
		return err
	}
	inits, err := listOf(m["initContainers"])
	if err != nil {
		return err
	}
	if full && len(containers) == 0 {
		return deny("pod_no_containers")
	}
	if len(containers)+len(inits) > lim.MaxContainers {
		return deny("pod_too_many_containers")
	}
	for _, c := range append(append([]any{}, containers...), inits...) {
		if err := p.checkContainer(c, full, podNonRoot); err != nil {
			return err
		}
	}
	vols, err := listOf(m["volumes"])
	if err != nil {
		return err
	}
	if len(vols) > lim.MaxVolumes {
		return deny("pod_too_many_volumes")
	}
	for _, v := range vols {
		if err := p.checkVolume(v); err != nil {
			return err
		}
	}
	return nil
}

func listOf(v any) ([]any, error) {
	if v == nil {
		return nil, nil
	}
	l, ok := v.([]any)
	if !ok {
		return nil, deny("body_invalid")
	}
	return l, nil
}

func (p *Policy) checkVolume(v any) error {
	m, ok := asMap(v)
	if !ok {
		return deny("body_invalid")
	}
	for k, val := range m {
		switch {
		case k == "hostPath":
			return deny("pod_hostpath")
		case k == "projected":
			return deny("pod_projected")
		case !volumeKeys[k]:
			return deny("pod_volume_type")
		case k == "secret" && val != nil:
			sm, ok := asMap(val)
			if !ok || !p.secretAllowed(sm["secretName"]) {
				return deny("pod_secret_ref")
			}
		}
	}
	return nil
}

func (p *Policy) checkContainer(v any, full, podNonRoot bool) error {
	m, ok := asMap(v)
	if !ok {
		return deny("body_invalid")
	}
	lim := p.lim.Pod
	for k, val := range m {
		if !containerKeys[k] {
			return deny("pod_field")
		}
		if val == nil && !full && securityKeys[k] {
			return deny("patch_null_security")
		}
	}
	img, hasImg := m["image"]
	if full || hasImg {
		s, ok := img.(string)
		if !ok || !validImage(s, lim.MaxImageRefBytes) {
			return deny("pod_image")
		}
	}
	envs, err := listOf(m["env"])
	if err != nil {
		return err
	}
	if len(envs) > lim.MaxEnvVars {
		return deny("pod_too_many_env")
	}
	for _, e := range envs {
		if err := p.checkEnv(e); err != nil {
			return err
		}
	}
	froms, err := listOf(m["envFrom"])
	if err != nil {
		return err
	}
	for _, e := range froms {
		em, ok := asMap(e)
		if !ok {
			return deny("body_invalid")
		}
		for k, val := range em {
			switch k {
			case "prefix", "configMapRef":
			case "secretRef":
				sm, ok := asMap(val)
				if !ok || !p.secretAllowed(sm["name"]) {
					return deny("pod_secret_ref")
				}
			default:
				return deny("pod_field")
			}
		}
	}
	ports, err := listOf(m["ports"])
	if err != nil {
		return err
	}
	for _, pt := range ports {
		pm, ok := asMap(pt)
		if !ok {
			return deny("body_invalid")
		}
		for k := range pm {
			switch k {
			case "name", "containerPort", "protocol":
			case "hostPort", "hostIP":
				return deny("pod_hostport")
			default:
				return deny("pod_field")
			}
		}
	}
	ctrNonRoot, escalationOff := false, false
	if sv, has := m["securityContext"]; has && sv != nil {
		sc, ok := asMap(sv)
		if !ok {
			return deny("body_invalid")
		}
		if err := p.checkSecCtx(sc, ctrCtxKeys, full); err != nil {
			return err
		}
		ctrNonRoot, _ = sc["runAsNonRoot"].(bool)
		if b, ok := sc["allowPrivilegeEscalation"].(bool); ok && !b {
			escalationOff = true
		}
	}
	if full {
		if !ctrNonRoot && !podNonRoot {
			return deny("pod_nonroot_required")
		}
		if !escalationOff {
			return deny("pod_escalation_required")
		}
	}
	return nil
}

func (p *Policy) checkEnv(v any) error {
	m, ok := asMap(v)
	if !ok {
		return deny("body_invalid")
	}
	for k, val := range m {
		switch k {
		case "name", "value":
		case "valueFrom":
			vf, ok := asMap(val)
			if !ok {
				return deny("body_invalid")
			}
			for fk, fv := range vf {
				switch fk {
				case "configMapKeyRef", "fieldRef", "resourceFieldRef":
				case "secretKeyRef":
					sm, ok := asMap(fv)
					if !ok || !p.secretAllowed(sm["name"]) {
						return deny("pod_secret_ref")
					}
				default:
					return deny("pod_field")
				}
			}
		default:
			return deny("pod_field")
		}
	}
	return nil
}

// checkSecCtx validates a pod or container security context. Explicit
// settings that widen privilege are refused; unknown fields (SELinux,
// Windows, sysctls and so on) are refused by the allowlist.
func (p *Policy) checkSecCtx(sc map[string]any, allowed map[string]bool, full bool) error {
	for k, v := range sc {
		if v == nil && !full && securityKeys[k] {
			return deny("patch_null_security")
		}
		switch k {
		case "sysctls":
			return deny("pod_sysctls")
		case "seLinuxOptions", "windowsOptions":
			return deny("pod_" + strings.ToLower(k))
		}
		if !allowed[k] {
			return deny("pod_field")
		}
	}
	if b, ok := sc["privileged"].(bool); ok && b {
		return deny("pod_privileged")
	}
	if b, ok := sc["allowPrivilegeEscalation"].(bool); ok && b {
		return deny("pod_privilege_escalation")
	}
	if b, ok := sc["runAsNonRoot"].(bool); ok && !b {
		return deny("pod_run_as_root")
	}
	if n, ok := sc["runAsUser"].(json.Number); ok && n.String() == "0" {
		return deny("pod_run_as_root")
	}
	if s, ok := sc["procMount"].(string); ok && s != "Default" {
		return deny("pod_procmount")
	}
	if cv, ok := asMap(sc["capabilities"]); ok {
		for k, v := range cv {
			if k != "add" && k != "drop" {
				return deny("pod_field")
			}
			if l, _ := v.([]any); k == "add" && len(l) > 0 {
				return deny("pod_capabilities")
			}
		}
	}
	if sp, ok := asMap(sc["seccompProfile"]); ok {
		if t, _ := sp["type"].(string); t == "Unconfined" {
			return deny("pod_seccomp")
		}
	}
	return nil
}

func (p *Policy) checkSecret(root, meta map[string]any) error {
	t, _ := root["type"].(string)
	switch t {
	case "kubernetes.io/service-account-token":
		return deny("secret_sa_token")
	case "kubernetes.io/dockerconfigjson", "kubernetes.io/dockercfg":
		if !p.cfg.AllowDockerConfig {
			return deny("secret_dockerconfig")
		}
	}
	if ann, ok := asMap(meta["annotations"]); ok {
		for k := range ann {
			if strings.HasPrefix(k, "kubernetes.io/service-account.") {
				return deny("secret_sa_annotation")
			}
		}
	}
	return nil
}

func (p *Policy) checkService(root map[string]any) error {
	spec, ok := asMap(root["spec"])
	if !ok || p.cfg.AllowServiceExposure {
		return nil
	}
	if l, _ := spec["externalIPs"].([]any); len(l) > 0 {
		return deny("service_external_ips")
	}
	if _, has := spec["externalName"]; has {
		return deny("service_exposure")
	}
	switch t, _ := spec["type"].(string); t {
	case "ExternalName", "NodePort", "LoadBalancer":
		return deny("service_exposure")
	}
	return nil
}

// ingressAnnotations are the controller annotations accepted by default.
var ingressAnnotations = keys(
	"kubernetes.io/ingress.class", "cert-manager.io/cluster-issuer", "cert-manager.io/issuer",
	"nginx.ingress.kubernetes.io/rewrite-target", "nginx.ingress.kubernetes.io/ssl-redirect",
	"nginx.ingress.kubernetes.io/proxy-body-size", "nginx.ingress.kubernetes.io/proxy-read-timeout",
	"nginx.ingress.kubernetes.io/proxy-send-timeout", "nginx.ingress.kubernetes.io/backend-protocol",
	"traefik.ingress.kubernetes.io/router.entrypoints", "traefik.ingress.kubernetes.io/router.tls",
)

func (p *Policy) checkIngress(meta map[string]any) error {
	ann, ok := asMap(meta["annotations"])
	if !ok {
		return nil
	}
	for k := range ann {
		lk := strings.ToLower(k)
		if strings.Contains(lk, "snippet") || strings.Contains(lk, "auth-url") || strings.Contains(lk, "auth-signin") {
			return deny("ingress_annotation")
		}
		if !ingressAnnotations[k] && !p.ingressExtra[k] {
			return deny("ingress_annotation")
		}
	}
	return nil
}

func validImage(ref string, limit int) bool {
	if ref == "" || len(ref) > limit {
		return false
	}
	for i := 0; i < len(ref); i++ {
		if ref[i] <= 0x20 || ref[i] >= 0x7f {
			return false
		}
	}
	return !strings.HasPrefix(ref, "-")
}
