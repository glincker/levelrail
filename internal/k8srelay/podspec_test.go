package k8srelay

import (
	"fmt"
	"strings"
	"testing"
)

func deployBody(podSpec string) []byte {
	return []byte(fmt.Sprintf(`{"metadata":{"name":"web","namespace":"apps"},"spec":{"template":{"spec":%s}}}`, podSpec))
}

func TestValidateBodyWorkloads(t *testing.T) {
	d := Decision{Method: "PUT", Target: Target{Resource: "deployments", Namespace: "apps", Name: "web"}}
	lim := DefaultLimits()
	ok := `{"containers":[{"name":"a","image":"nginx:1.27","securityContext":{"runAsNonRoot":true,"runAsUser":1000}}]}`
	if err := ValidateBody(d, "application/json", deployBody(ok), lim); err != nil {
		t.Fatalf("valid rejected: %v", err)
	}
	bad := map[string]string{
		"pod_privileged":           `{"containers":[{"name":"a","image":"x","securityContext":{"privileged":true}}]}`,
		"pod_privilege_escalation": `{"containers":[{"name":"a","image":"x","securityContext":{"allowPrivilegeEscalation":true}}]}`,
		"pod_host_namespace":       `{"hostNetwork":true,"containers":[{"name":"a","image":"x"}]}`,
		"pod_hostpath":             `{"volumes":[{"name":"v","hostPath":{"path":"/"}}],"containers":[{"name":"a","image":"x"}]}`,
		"pod_capabilities":         `{"containers":[{"name":"a","image":"x","securityContext":{"capabilities":{"add":["NET_ADMIN"]}}}]}`,
		"pod_run_as_root":          `{"securityContext":{"runAsNonRoot":false},"containers":[{"name":"a","image":"x"}]}`,
		"pod_image":                `{"containers":[{"name":"a"}]}`,
		"pod_ephemeral":            `{"ephemeralContainers":[{"name":"d"}],"containers":[{"name":"a","image":"x"}]}`,
		"pod_no_containers":        `{}`,
		"pod_procmount":            `{"containers":[{"name":"a","image":"x","securityContext":{"procMount":"Unmasked"}}]}`,
	}
	for rule, spec := range bad {
		err := ValidateBody(d, "application/json", deployBody(spec), lim)
		if ruleOf(err) != rule {
			t.Errorf("%s: got %v", rule, err)
		}
	}
	for _, spec := range []string{"hostPID", "hostIPC"} {
		body := deployBody(fmt.Sprintf(`{"%s":true,"containers":[{"name":"a","image":"x"}]}`, spec))
		if err := ValidateBody(d, "application/json", body, lim); err == nil {
			t.Errorf("%s accepted", spec)
		}
	}
}

func TestValidateBodyLimitsAndShape(t *testing.T) {
	d := Decision{Method: "POST", Target: Target{Resource: "deployments", Namespace: "apps"}}
	lim := DefaultLimits()
	lim.Pod.MaxContainers = 1
	two := deployBody(`{"containers":[{"name":"a","image":"x"},{"name":"b","image":"y"}]}`)
	if err := ValidateBody(d, "application/json", two, lim); err == nil {
		t.Error("container cap not applied")
	}
	long := deployBody(`{"containers":[{"name":"a","image":"` + strings.Repeat("a", 600) + `"}]}`)
	if err := ValidateBody(d, "application/json", long, DefaultLimits()); err == nil {
		t.Error("image size cap not applied")
	}
	for name, tc := range map[string]struct{ ct, body string }{
		"json patch":      {"application/json-patch+json", `[]`},
		"apply patch":     {"application/apply-patch+yaml", `{}`},
		"no type":         {"", `{}`},
		"not object":      {"application/json", `[1]`},
		"invalid":         {"application/json", `{"a":`},
		"other namespace": {"application/json", `{"metadata":{"namespace":"kube-system"}}`},
	} {
		if err := ValidateBody(d, tc.ct, []byte(tc.body), DefaultLimits()); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	patch := Decision{Method: "PATCH", Target: Target{Resource: "deployments", Namespace: "apps", Name: "web"}}
	if err := ValidateBody(patch, "application/merge-patch+json", []byte(`{"spec":{"replicas":2}}`), DefaultLimits()); err != nil {
		t.Errorf("replica patch rejected: %v", err)
	}
	priv := []byte(`{"spec":{"template":{"spec":{"hostNetwork":true}}}}`)
	if err := ValidateBody(patch, "application/merge-patch+json", priv, DefaultLimits()); err == nil {
		t.Error("privileged patch accepted")
	}
	rename := Decision{Method: "PUT", Target: Target{Resource: "services", Namespace: "apps", Name: "a"}}
	if err := ValidateBody(rename, "application/json", []byte(`{"metadata":{"name":"b"}}`), DefaultLimits()); err == nil {
		t.Error("name mismatch accepted")
	}
}
