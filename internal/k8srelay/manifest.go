package k8srelay

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
)

// AgentNamespace is where the cluster agent runs; it is the only namespace the manifest creates.
const AgentNamespace = "levelrail-agent"

var reImageDigest = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^[a-z0-9][a-zA-Z0-9._:/-]{0,200}@sha256:[0-9a-f]{64}$`)
})

// ManifestInput is everything the install manifest needs. JoinToken is a one-time credential:
// callers print the manifest to the operator once and never log or store it.
type ManifestInput struct {
	Cluster          string
	Image            string // must be pinned by digest
	ControlPlaneAddr string // host:port the agent dials
	CAFingerprint    string
	JoinToken        string
	Config           Config
}

// Validate refuses anything that could widen scope or smuggle YAML.
func (in ManifestInput) Validate() error {
	switch {
	case !reDNSLabel().MatchString(in.Cluster):
		return errors.New("k8srelay: invalid cluster name")
	case !reImageDigest().MatchString(in.Image):
		return errors.New("k8srelay: agent image must be pinned by digest")
	case !reManifestToken().MatchString(in.ControlPlaneAddr):
		return errors.New("k8srelay: invalid control plane address")
	case in.CAFingerprint != "" && !reManifestToken().MatchString(in.CAFingerprint):
		return errors.New("k8srelay: invalid ca fingerprint")
	case !reManifestToken().MatchString(in.JoinToken):
		return errors.New("k8srelay: invalid join token")
	case len(in.Config.Namespaces) == 0:
		return errors.New("k8srelay: at least one namespace is required")
	}
	for _, ns := range in.Config.Namespaces {
		if ns == AgentNamespace {
			return errors.New("k8srelay: the agent namespace cannot be a target")
		}
	}
	return in.Config.Validate()
}

var reManifestToken = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[A-Za-z0-9._:-]{1,256}$`) })

// RenderManifest returns the multi-document YAML the operator applies with their own kubectl.
func RenderManifest(in ManifestInput) (string, error) {
	if err := in.Validate(); err != nil {
		return "", err
	}
	var b strings.Builder
	doc := func(format string, a ...any) {
		if b.Len() > 0 {
			b.WriteString("---\n")
		}
		_, _ = fmt.Fprintf(&b, format, a...)
	}
	labels := "app.kubernetes.io/name: levelrail-cluster-agent\n    app.kubernetes.io/managed-by: levelrail"
	doc("apiVersion: v1\nkind: Namespace\nmetadata:\n  name: %s\n  labels:\n    pod-security.kubernetes.io/enforce: restricted\n", AgentNamespace)
	for _, ns := range in.Config.Namespaces {
		doc("apiVersion: v1\nkind: Namespace\nmetadata:\n  name: %s\n  labels:\n    pod-security.kubernetes.io/enforce: restricted\n", ns)
	}
	doc("apiVersion: v1\nkind: ServiceAccount\nmetadata:\n  name: levelrail-agent\n  namespace: %s\n  labels:\n    %s\nautomountServiceAccountToken: true\n", AgentNamespace, labels)
	// The identity Secret is the one object the agent may update, by name only.
	doc("apiVersion: rbac.authorization.k8s.io/v1\nkind: Role\nmetadata:\n  name: levelrail-agent-identity\n  namespace: %s\nrules:\n  - apiGroups: [\"\"]\n    resources: [\"secrets\"]\n    resourceNames: [\"levelrail-agent-identity\"]\n    verbs: [\"get\", \"update\"]\n", AgentNamespace)
	doc("apiVersion: rbac.authorization.k8s.io/v1\nkind: RoleBinding\nmetadata:\n  name: levelrail-agent-identity\n  namespace: %[1]s\nroleRef:\n  apiGroup: rbac.authorization.k8s.io\n  kind: Role\n  name: levelrail-agent-identity\nsubjects:\n  - kind: ServiceAccount\n    name: levelrail-agent\n    namespace: %[1]s\n", AgentNamespace)
	for _, ns := range in.Config.Namespaces {
		doc("apiVersion: rbac.authorization.k8s.io/v1\nkind: Role\nmetadata:\n  name: levelrail-agent\n  namespace: %s\nrules:\n%s", ns, namespaceRules(in.Config.Writes))
		doc("apiVersion: rbac.authorization.k8s.io/v1\nkind: RoleBinding\nmetadata:\n  name: levelrail-agent\n  namespace: %[1]s\nroleRef:\n  apiGroup: rbac.authorization.k8s.io\n  kind: Role\n  name: levelrail-agent\nsubjects:\n  - kind: ServiceAccount\n    name: levelrail-agent\n    namespace: %[2]s\n", ns, AgentNamespace)
	}
	if in.Config.ClusterRead {
		doc("apiVersion: rbac.authorization.k8s.io/v1\nkind: ClusterRole\nmetadata:\n  name: levelrail-agent-read\nrules:\n  - apiGroups: [\"\"]\n    resources: [\"nodes\", \"namespaces\"]\n    verbs: [\"get\", \"list\"]\n  - apiGroups: [\"networking.k8s.io\"]\n    resources: [\"ingresses\"]\n    verbs: [\"get\", \"list\"]\n  - apiGroups: [\"authorization.k8s.io\"]\n    resources: [\"selfsubjectrulesreviews\"]\n    verbs: [\"create\"]\n")
		doc("apiVersion: rbac.authorization.k8s.io/v1\nkind: ClusterRoleBinding\nmetadata:\n  name: levelrail-agent-read\nroleRef:\n  apiGroup: rbac.authorization.k8s.io\n  kind: ClusterRole\n  name: levelrail-agent-read\nsubjects:\n  - kind: ServiceAccount\n    name: levelrail-agent\n    namespace: %s\n", AgentNamespace)
	}
	doc("apiVersion: v1\nkind: Secret\nmetadata:\n  name: levelrail-agent-identity\n  namespace: %s\ntype: Opaque\nstringData:\n  join-token: %q\n  control-plane: %q\n  ca-fingerprint: %q\n", AgentNamespace, in.JoinToken, in.ControlPlaneAddr, in.CAFingerprint)
	doc(deploymentYAML, AgentNamespace, labels, in.Cluster, in.Image, strings.Join(in.Config.Namespaces, ","), in.Config.Writes, in.Config.ClusterRead)
	return b.String(), nil
}

func namespaceRules(writes bool) string {
	read := `  - apiGroups: [""]
    resources: ["pods", "pods/log", "events"]
    verbs: ["get", "list", "watch"]
  - apiGroups: ["apps"]
    resources: ["replicasets"]
    verbs: ["get", "list", "watch"]
`
	if !writes {
		return read + `  - apiGroups: [""]
    resources: ["services", "secrets", "configmaps"]
    verbs: ["get", "list", "watch"]
  - apiGroups: ["apps"]
    resources: ["deployments"]
    verbs: ["get", "list", "watch"]
  - apiGroups: ["networking.k8s.io"]
    resources: ["ingresses"]
    verbs: ["get", "list", "watch"]
`
	}
	const w = `["get", "list", "watch", "create", "update", "patch", "delete"]`
	return read + `  - apiGroups: [""]
    resources: ["services", "secrets", "configmaps"]
    verbs: ` + w + `
  - apiGroups: ["apps"]
    resources: ["deployments"]
    verbs: ` + w + `
  - apiGroups: ["networking.k8s.io"]
    resources: ["ingresses"]
    verbs: ` + w + "\n"
}

// Recreate keeps two pods from ever sharing one node identity.
const deploymentYAML = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: levelrail-agent
  namespace: %[1]s
  labels:
    %[2]s
spec:
  replicas: 1
  strategy:
    type: Recreate
  selector:
    matchLabels:
      app.kubernetes.io/name: levelrail-cluster-agent
  template:
    metadata:
      labels:
        app.kubernetes.io/name: levelrail-cluster-agent
    spec:
      serviceAccountName: levelrail-agent
      securityContext:
        runAsNonRoot: true
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: agent
          image: %[4]s
          env:
            - name: APP_K8S_RELAY_CLUSTER
              value: %[3]q
            - name: APP_K8S_RELAY_NAMESPACES
              value: %[5]q
            - name: APP_K8S_RELAY_WRITES
              value: "%[6]t"
            - name: APP_K8S_RELAY_CLUSTER_READ
              value: "%[7]t"
            - name: APP_JOIN_TOKEN
              valueFrom:
                secretKeyRef:
                  name: levelrail-agent-identity
                  key: join-token
            - name: APP_CONTROL_PLANE_ADDR
              valueFrom:
                secretKeyRef:
                  name: levelrail-agent-identity
                  key: control-plane
            - name: APP_CA_FINGERPRINT
              valueFrom:
                secretKeyRef:
                  name: levelrail-agent-identity
                  key: ca-fingerprint
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: ["ALL"]
          resources:
            requests:
              cpu: 20m
              memory: 32Mi
            limits:
              cpu: 200m
              memory: 128Mi
`
