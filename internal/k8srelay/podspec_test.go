package k8srelay

import (
	"fmt"
	"strings"
	"testing"
)

const safeCtr = `{"name":"a","image":"nginx:1.27","securityContext":{"runAsNonRoot":true,"allowPrivilegeEscalation":false}}`

func deployBody(podSpec string) []byte {
	return []byte(fmt.Sprintf(`{"metadata":{"name":"web","namespace":"apps"},"spec":{"template":{"spec":%s}}}`, podSpec))
}

func podWith(extra string) string {
	if extra != "" {
		extra += ","
	}
	return `{` + extra + `"automountServiceAccountToken":false,"containers":[` + safeCtr + `]}`
}

func vb(cfg Config, method string, target Target, ct string, body []byte) error {
	p, err := NewPolicy(cfg, DefaultLimits())
	if err != nil {
		return err
	}
	return p.ValidateBody(Decision{Method: method, Target: target}, ct, body)
}

var deployT = Target{Resource: "deployments", Namespace: "apps", Name: "web"}

func TestValidateBodyWorkloads(t *testing.T) {
	if err := vb(Config{}, "PUT", deployT, "application/json", deployBody(podWith(""))); err != nil {
		t.Fatalf("valid rejected: %v", err)
	}
	bad := map[string]string{
		"pod_privileged":           `{"containers":[{"name":"a","image":"x","securityContext":{"privileged":true,"runAsNonRoot":true,"allowPrivilegeEscalation":false}}]}`,
		"pod_privilege_escalation": `{"containers":[{"name":"a","image":"x","securityContext":{"allowPrivilegeEscalation":true,"runAsNonRoot":true}}]}`,
		"pod_host_namespace":       podWith(`"hostNetwork":true`),
		"pod_hostpath":             podWith(`"volumes":[{"name":"v","hostPath":{"path":"/"}}]`),
		"pod_capabilities":         `{"containers":[{"name":"a","image":"x","securityContext":{"capabilities":{"add":["NET_ADMIN"]}}}]}`,
		"pod_run_as_root":          podWith(`"securityContext":{"runAsNonRoot":false}`),
		"pod_image":                `{"containers":[{"name":"a"}]}`,
		"pod_ephemeral":            podWith(`"ephemeralContainers":[{"name":"d"}]`),
		"pod_no_containers":        `{"automountServiceAccountToken":false}`,
		"pod_procmount":            `{"containers":[{"name":"a","image":"x","securityContext":{"procMount":"Unmasked"}}]}`,
		"pod_field":                podWith(`"nodeName":"n1"`),
		"pod_projected":            podWith(`"volumes":[{"name":"v","projected":{"sources":[{"serviceAccountToken":{"path":"t"}}]}}]`),
		"pod_volume_type":          podWith(`"volumes":[{"name":"v","nfs":{"server":"x","path":"/"}}]`),
		"pod_secret_ref":           podWith(`"volumes":[{"name":"v","secret":{"secretName":"other"}}]`),
		"pod_service_account":      podWith(`"serviceAccountName":"admin"`),
		"pod_sa_token":             `{"containers":[` + safeCtr + `]}`,
		"pod_hostport":             `{"automountServiceAccountToken":false,"containers":[{"name":"a","image":"x","ports":[{"containerPort":80,"hostPort":80}],"securityContext":{"runAsNonRoot":true,"allowPrivilegeEscalation":false}}]}`,
		"pod_sysctls":              podWith(`"securityContext":{"runAsNonRoot":true,"sysctls":[{"name":"a","value":"1"}]}`),
		"pod_seccomp":              podWith(`"securityContext":{"seccompProfile":{"type":"Unconfined"}}`),
		"pod_selinuxoptions":       podWith(`"securityContext":{"seLinuxOptions":{"level":"s0"}}`),
		"pod_nonroot_required":     `{"automountServiceAccountToken":false,"containers":[{"name":"a","image":"x","securityContext":{"allowPrivilegeEscalation":false}}]}`,
		"pod_escalation_required":  `{"automountServiceAccountToken":false,"containers":[{"name":"a","image":"x","securityContext":{"runAsNonRoot":true}}]}`,
	}
	for rule, spec := range bad {
		if rule != "pod_sa_token" && !strings.Contains(spec, "automount") {
			spec = `{"automountServiceAccountToken":false,` + spec[1:]
		}
		if got := ruleOf(vb(Config{}, "PUT", deployT, "application/json", deployBody(spec))); got != rule {
			t.Errorf("%s: got %q", rule, got)
		}
	}
	for _, k := range []string{"hostPID", "hostIPC"} {
		if err := vb(Config{}, "PUT", deployT, "application/json", deployBody(podWith(`"`+k+`":true`))); err == nil {
			t.Errorf("%s accepted", k)
		}
	}
}

func TestValidateBodyDuplicateAndCaseKeys(t *testing.T) {
	cases := map[string]string{
		"hostPID":    podWith(`"hostPID":true,"HostPID":false`),
		"privileged": `{"containers":[{"name":"a","image":"x","securityContext":{"privileged":true,"Privileged":false,"runAsNonRoot":true,"allowPrivilegeEscalation":false}}]}`,
		"hostPath":   podWith(`"volumes":[{"name":"v","hostPath":{"path":"/"},"HOSTPATH":null}]`),
		"exact dup":  podWith(`"hostPID":false,"hostPID":true`),
	}
	for name, spec := range cases {
		if got := ruleOf(vb(Config{}, "PUT", deployT, "application/json", deployBody(spec))); got != "body_duplicate_key" {
			t.Errorf("%s: got %q", name, got)
		}
	}
}

func TestValidateBodyConfiguredAllowances(t *testing.T) {
	cfg := Config{ServiceAccount: "levelrail-app", AllowedSecrets: []string{"db"}}
	spec := `{"serviceAccountName":"levelrail-app","automountServiceAccountToken":false,"imagePullSecrets":[{"name":"db"}],` +
		`"volumes":[{"name":"v","secret":{"secretName":"db"}},{"name":"c","emptyDir":{}}],` +
		`"containers":[{"name":"a","image":"x","envFrom":[{"secretRef":{"name":"db"}}],"env":[{"name":"K","valueFrom":{"secretKeyRef":{"name":"db","key":"k"}}}],` +
		`"securityContext":{"runAsNonRoot":true,"allowPrivilegeEscalation":false,"capabilities":{"drop":["ALL"]}}}]}`
	if err := vb(cfg, "PUT", deployT, "application/json", deployBody(spec)); err != nil {
		t.Fatalf("configured allowances rejected: %v", err)
	}
	if err := vb(Config{AllowServiceAccountToken: true}, "PUT", deployT, "application/json", deployBody(`{"containers":[`+safeCtr+`]}`)); err != nil {
		t.Fatalf("sa token allowed by config rejected: %v", err)
	}
}

func TestValidateBodyLimitsAndShape(t *testing.T) {
	post := Target{Resource: "deployments", Namespace: "apps"}
	p, _ := NewPolicy(Config{}, func() Limits { l := DefaultLimits(); l.Pod.MaxContainers = 1; return l }())
	two := deployBody(`{"automountServiceAccountToken":false,"containers":[` + safeCtr + `,` + safeCtr + `]}`)
	if err := p.ValidateBody(Decision{Method: "POST", Target: post}, "application/json", two); err == nil {
		t.Error("container cap not applied")
	}
	long := deployBody(`{"automountServiceAccountToken":false,"containers":[{"name":"a","image":"` + strings.Repeat("a", 600) + `"}]}`)
	if err := vb(Config{}, "POST", post, "application/json", long); err == nil {
		t.Error("image size cap not applied")
	}
	for name, tc := range map[string]struct{ ct, body string }{
		"json patch":      {"application/json-patch+json", `[]`},
		"apply patch":     {"application/apply-patch+yaml", `{}`},
		"no type":         {"", `{}`},
		"not object":      {"application/json", `[1]`},
		"invalid":         {"application/json", `{"a":`},
		"trailing":        {"application/json", `{} {}`},
		"other namespace": {"application/json", `{"metadata":{"namespace":"kube-system"}}`},
	} {
		if err := vb(Config{}, "POST", post, tc.ct, []byte(tc.body)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if err := vb(Config{}, "PATCH", deployT, "application/merge-patch+json", []byte(`{"spec":{"replicas":2}}`)); err != nil {
		t.Errorf("replica patch rejected: %v", err)
	}
	if err := vb(Config{}, "PATCH", deployT, "application/merge-patch+json", []byte(`{"spec":{"template":{"spec":{"hostNetwork":true}}}}`)); err == nil {
		t.Error("privileged patch accepted")
	}
	svc := Target{Resource: "services", Namespace: "apps", Name: "a"}
	if err := vb(Config{}, "PUT", svc, "application/json", []byte(`{"metadata":{"name":"b"}}`)); err == nil {
		t.Error("name mismatch accepted")
	}
}

func TestValidateBodyPatchHardening(t *testing.T) {
	for name, body := range map[string]string{
		"directive":         `{"spec":{"template":{"spec":{"$patch":"replace"}}}}`,
		"retain keys":       `{"spec":{"template":{"spec":{"$retainKeys":["containers"]}}}}`,
		"null secctx":       `{"spec":{"template":{"spec":{"containers":[{"name":"a","securityContext":null}]}}}}`,
		"null runasnonroot": `{"spec":{"template":{"spec":{"securityContext":{"runAsNonRoot":null}}}}}`,
		"null automount":    `{"spec":{"template":{"spec":{"automountServiceAccountToken":null}}}}`,
	} {
		if err := vb(Config{}, "PATCH", deployT, "application/strategic-merge-patch+json", []byte(body)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestValidateBodySecretServiceIngress(t *testing.T) {
	sec := Target{Resource: "secrets", Namespace: "apps", Name: "s"}
	svc := Target{Resource: "services", Namespace: "apps", Name: "s"}
	ing := Target{Resource: "ingresses", Namespace: "apps", Name: "s"}
	cases := []struct {
		name string
		cfg  Config
		t    Target
		body string
		rule string
	}{
		{"sa token secret", Config{}, sec, `{"type":"kubernetes.io/service-account-token"}`, "secret_sa_token"},
		{"sa annotation", Config{}, sec, `{"metadata":{"annotations":{"kubernetes.io/service-account.name":"default"}}}`, "secret_sa_annotation"},
		{"dockerconfig", Config{}, sec, `{"type":"kubernetes.io/dockerconfigjson"}`, "secret_dockerconfig"},
		{"dockerconfig ok", Config{AllowDockerConfig: true}, sec, `{"type":"kubernetes.io/dockerconfigjson"}`, ""},
		{"opaque ok", Config{}, sec, `{"type":"Opaque","stringData":{"a":"b"}}`, ""},
		{"external ips", Config{}, svc, `{"spec":{"externalIPs":["1.2.3.4"]}}`, "service_external_ips"},
		{"external name", Config{}, svc, `{"spec":{"type":"ExternalName","externalName":"x.example"}}`, "service_exposure"},
		{"nodeport", Config{}, svc, `{"spec":{"type":"NodePort"}}`, "service_exposure"},
		{"loadbalancer", Config{}, svc, `{"spec":{"type":"LoadBalancer"}}`, "service_exposure"},
		{"loadbalancer ok", Config{AllowServiceExposure: true}, svc, `{"spec":{"type":"LoadBalancer"}}`, ""},
		{"clusterip ok", Config{}, svc, `{"spec":{"type":"ClusterIP"}}`, ""},
		{"snippet", Config{}, ing, `{"metadata":{"annotations":{"nginx.ingress.kubernetes.io/configuration-snippet":"x"}}}`, "ingress_annotation"},
		{"auth url", Config{}, ing, `{"metadata":{"annotations":{"nginx.ingress.kubernetes.io/auth-url":"http://x"}}}`, "ingress_annotation"},
		{"unknown annotation", Config{}, ing, `{"metadata":{"annotations":{"example.com/x":"1"}}}`, "ingress_annotation"},
		{"known annotation", Config{}, ing, `{"metadata":{"annotations":{"kubernetes.io/ingress.class":"nginx"}}}`, ""},
		{"extra annotation", Config{IngressAnnotations: []string{"example.com/x"}}, ing, `{"metadata":{"annotations":{"example.com/x":"1"}}}`, ""},
	}
	for _, tc := range cases {
		if got := ruleOf(vb(tc.cfg, "PUT", tc.t, "application/json", []byte(tc.body))); got != tc.rule {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.rule)
		}
	}
}
