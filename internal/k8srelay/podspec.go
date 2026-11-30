package k8srelay

import (
	"bytes"
	"encoding/json"
	"mime"
	"strings"
)

type secCtx struct {
	Privileged               *bool  `json:"privileged"`
	AllowPrivilegeEscalation *bool  `json:"allowPrivilegeEscalation"`
	RunAsNonRoot             *bool  `json:"runAsNonRoot"`
	RunAsUser                *int64 `json:"runAsUser"`
	ProcMount                string `json:"procMount"`
	Capabilities             *struct {
		Add []string `json:"add"`
	} `json:"capabilities"`
}

type containerSpec struct {
	Name            string            `json:"name"`
	Image           string            `json:"image"`
	SecurityContext *secCtx           `json:"securityContext"`
	Env             []json.RawMessage `json:"env"`
}

type podSpec struct {
	HostNetwork         bool              `json:"hostNetwork"`
	HostPID             bool              `json:"hostPID"`
	HostIPC             bool              `json:"hostIPC"`
	SecurityContext     *secCtx           `json:"securityContext"`
	Containers          []containerSpec   `json:"containers"`
	InitContainers      []containerSpec   `json:"initContainers"`
	EphemeralContainers []json.RawMessage `json:"ephemeralContainers"`
	Volumes             []struct {
		HostPath json.RawMessage `json:"hostPath"`
	} `json:"volumes"`
}

type workload struct {
	Metadata struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	} `json:"metadata"`
	Spec struct {
		podSpec
		Template struct {
			Spec *podSpec `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
}

// ValidateBody checks a write body against the decision: content type, JSON
// shape, namespace and name consistency, and workload safety for Deployments.
func ValidateBody(d Decision, contentType string, body []byte, lim Limits) error {
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return deny("content_type")
	}
	switch mt {
	case "application/json", "application/merge-patch+json", "application/strategic-merge-patch+json":
	default:
		return deny("content_type")
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return deny("body_invalid")
	}
	var w workload
	if err := json.Unmarshal(trimmed, &w); err != nil {
		return deny("body_invalid")
	}
	if w.Metadata.Namespace != "" && w.Metadata.Namespace != d.Target.Namespace {
		return deny("body_namespace")
	}
	if d.Target.Name != "" && w.Metadata.Name != "" && w.Metadata.Name != d.Target.Name {
		return deny("body_name")
	}
	if d.Target.Resource != "deployments" && d.Target.Resource != "pods" {
		return nil
	}
	full := d.Method == "POST" || d.Method == "PUT"
	spec := &w.Spec.podSpec
	if d.Target.Resource == "deployments" {
		spec = w.Spec.Template.Spec
		if spec == nil {
			if full {
				return deny("pod_missing")
			}
			return nil
		}
	}
	return checkPodSpec(spec, full, lim.Pod)
}

// checkPodSpec refuses privileged or host-reaching specs. full demands image
// refs, patches only check the fields they carry.
func checkPodSpec(s *podSpec, full bool, lim PodLimits) error {
	if s.HostNetwork || s.HostPID || s.HostIPC {
		return deny("pod_host_namespace")
	}
	if len(s.EphemeralContainers) > 0 {
		return deny("pod_ephemeral")
	}
	if len(s.Volumes) > lim.MaxVolumes {
		return deny("pod_too_many_volumes")
	}
	for _, v := range s.Volumes {
		if len(v.HostPath) > 0 && string(v.HostPath) != "null" {
			return deny("pod_hostpath")
		}
	}
	if len(s.Containers)+len(s.InitContainers) > lim.MaxContainers {
		return deny("pod_too_many_containers")
	}
	if full && len(s.Containers) == 0 {
		return deny("pod_no_containers")
	}
	if err := checkSecCtx(s.SecurityContext); err != nil {
		return err
	}
	for _, list := range [][]containerSpec{s.Containers, s.InitContainers} {
		for _, c := range list {
			if len(c.Env) > lim.MaxEnvVars {
				return deny("pod_too_many_env")
			}
			if (full || c.Image != "") && !validImage(c.Image, lim.MaxImageRefBytes) {
				return deny("pod_image")
			}
			if err := checkSecCtx(c.SecurityContext); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkSecCtx(c *secCtx) error {
	if c == nil {
		return nil
	}
	switch {
	case c.Privileged != nil && *c.Privileged:
		return deny("pod_privileged")
	case c.AllowPrivilegeEscalation != nil && *c.AllowPrivilegeEscalation:
		return deny("pod_privilege_escalation")
	case c.RunAsNonRoot != nil && !*c.RunAsNonRoot:
		return deny("pod_run_as_root")
	case c.RunAsUser != nil && *c.RunAsUser == 0:
		return deny("pod_run_as_root")
	case c.Capabilities != nil && len(c.Capabilities.Add) > 0:
		return deny("pod_capabilities")
	case c.ProcMount != "" && c.ProcMount != "Default":
		return deny("pod_procmount")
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
