package runtimesettings

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Kubernetes cluster connection settings. Env values only seed the defaults.
const (
	KeyK8sClustersEnabled     = "k8s.clusters_enabled"
	KeyK8sInClusterEnabled    = "k8s.in_cluster_enabled"
	KeyK8sAllowPrivateAPI     = "k8s.allow_private_api" // gitleaks:allow
	KeyK8sRequestTimeout      = "k8s.request_timeout"
	KeyK8sKubeconfigMaxBytes  = "k8s.kubeconfig_max_bytes"
	KeyK8sMaxBodyBytes        = "k8s.max_body_bytes" // gitleaks:allow
	KeyK8sLogTailLinesMax     = "k8s.log_tail_lines_max"
	KeyK8sStatusPollInterval  = "k8s.status_poll_interval"
	KeyK8sDefaultNamespace    = "k8s.default_namespace"
	KeyK8sCPURequest          = "k8s.cpu_request"
	KeyK8sMemoryRequest       = "k8s.memory_request"
	KeyK8sCPULimit            = "k8s.cpu_limit" // gitleaks:allow
	KeyK8sMemoryLimit         = "k8s.memory_limit"
	KeyK8sMaxReplicas         = "k8s.max_replicas" // gitleaks:allow
	KeyK8sMaxEnvVars          = "k8s.max_env_vars"
	KeyK8sRunAsUser           = "k8s.run_as_user"
	KeyK8sAllowedNamespaces   = "k8s.allowed_namespaces"
	KeyK8sAllowUnverifiedHost = "k8s.allow_unverified_hosts"
	KeyK8sMaxEnvValueBytes    = "k8s.max_env_value_bytes"
	KeyK8sAllowClusterAdmin   = "k8s.allow_cluster_admin"
	KeyK8sLocalClustersOn     = "k8s.local_clusters_enabled"
	KeyK8sEKSEnabled          = "k8s.eks_enabled"
	KeyK8sEKSAnyHost          = "k8s.eks_any_server_host"
	KeyK8sGKEEnabled          = "k8s.gke_enabled"
	KeyK8sGKEAnyHost          = "k8s.gke_any_server_host"
	KeyK8sAKSEnabled          = "k8s.aks_enabled"
	KeyK8sAKSAnyHost          = "k8s.aks_any_server_host"
	KeyK8sEnvAsSecret         = "k8s.env_as_secret" //nolint:gosec // a setting name, not a credential
	KeyK8sAppTargetEnabled    = "k8s.app_target_enabled"
	KeyK8sK3sVersion          = "k8s.k3s_version"
	KeyK8sMaxCPU              = "k8s.max_cpu"
	KeyK8sMaxMemory           = "k8s.max_memory"
	KeyK8sReadinessPeriod     = "k8s.readiness_period_seconds"
	KeyK8sClusterAgentOn      = "k8s.cluster_agent_enabled"
	KeyK8sClusterAgentImage   = "k8s.cluster_agent_image"
	KeyK8sWorkloadsPageSize   = "k8s.workloads_page_size"
	k8sKubeconfigMaxBytesCeil = 8 << 20
	k8sMaxBodyBytesCeil       = 256 << 20
	k8sLogTailLinesCeil       = 100000
)

func init() {
	cat := CategoryExperimental
	boolDefWith := func(def, key, env, title, desc string, risk Risk) {
		Register(Definition{
			Key: key, Category: cat, Kind: KindBool, Default: def, Env: env, Apply: ApplyLive, Risk: risk,
			Title: title, Description: desc,
		})
	}
	boolDef := func(key, env, title, desc string, risk Risk) {
		boolDefWith("false", key, env, title, desc, risk)
	}
	// The connect-a-cluster switches that only add capability for root are on by default;
	// anything that weakens a guard stays off.
	boolDefOn := func(key, env, title, desc string) {
		boolDefWith("true", key, env, title, desc, RiskNormal)
	}
	boolDefOn(KeyK8sClustersEnabled, "APP_K8S_CLUSTERS_ENABLED", "Kubernetes clusters",
		"Lets root connect external Kubernetes clusters and deploy apps to them. On by default.")
	boolDef(KeyK8sInClusterEnabled, "APP_K8S_IN_CLUSTER_ENABLED", "Kubernetes in-cluster mode",
		"Allows connecting the cluster Levelrail itself runs in. Off by default.", RiskWeakensSecurity)
	boolDef(KeyK8sAllowPrivateAPI, "APP_K8S_ALLOW_PRIVATE_API", "Kubernetes private API servers",
		"Allows cluster API servers on private or loopback addresses (local Kind or k3d, private networks). Metadata and link-local addresses stay refused.", RiskWeakensSecurity)
	Register(Definition{
		Key: KeyK8sRequestTimeout, Category: cat, Kind: KindDuration, Default: "15s", Env: "APP_K8S_REQUEST_TIMEOUT", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Second, 5*time.Minute),
		Title:      "Kubernetes request timeout", Description: "How long one call to a cluster API server may take, from 1s to 5m.",
	})
	registerK8sInt(KeyK8sKubeconfigMaxBytes, "APP_K8S_KUBECONFIG_MAX_BYTES", "65536", "Kubeconfig size cap",
		"Largest kubeconfig document accepted on connect, in bytes.", 1024, k8sKubeconfigMaxBytesCeil)
	registerK8sInt(KeyK8sMaxBodyBytes, "APP_K8S_MAX_BODY_BYTES", "8388608", "Kubernetes response size cap",
		"Largest response body read from a cluster API server, in bytes.", 1024, k8sMaxBodyBytesCeil)
	registerK8sInt(KeyK8sLogTailLinesMax, "APP_K8S_LOG_TAIL_LINES_MAX", "500", "Kubernetes log tail cap",
		"Most log lines one pod log request may return.", 1, k8sLogTailLinesCeil)
	Register(Definition{
		Key: KeyK8sStatusPollInterval, Category: cat, Kind: KindDuration, Default: "10s", Env: "APP_K8S_STATUS_POLL_INTERVAL", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Second, time.Hour),
		Title:      "Kubernetes status poll interval", Description: "How often deployment status is refreshed from a cluster, from 1s to 1h.",
	})
	registerK8sQuantity(KeyK8sCPURequest, "APP_K8S_CPU_REQUEST", "100m", "Kubernetes CPU request",
		"CPU request set on every deployed container, as a Kubernetes quantity such as 100m.")
	registerK8sQuantity(KeyK8sMemoryRequest, "APP_K8S_MEMORY_REQUEST", "128Mi", "Kubernetes memory request",
		"Memory request set on every deployed container, as a Kubernetes quantity such as 128Mi.")
	registerK8sQuantity(KeyK8sCPULimit, "APP_K8S_CPU_LIMIT", "500m", "Kubernetes CPU limit",
		"CPU limit set on every deployed container, as a Kubernetes quantity such as 500m.")
	registerK8sQuantity(KeyK8sMemoryLimit, "APP_K8S_MEMORY_LIMIT", "512Mi", "Kubernetes memory limit",
		"Memory limit set on every deployed container, as a Kubernetes quantity such as 512Mi.")
	Register(Definition{
		Key: KeyK8sDefaultNamespace, Category: cat, Kind: KindString, Default: "levelrail-managed", Env: "APP_K8S_DEFAULT_NAMESPACE", Apply: ApplyLive,
		CheckValue: func(v string) error {
			if !k8sDNSLabel.MatchString(v) {
				return fmt.Errorf("must be a lowercase DNS label")
			}
			return nil
		},
		Title: "Kubernetes default namespace", Description: "Namespace used when a deploy request names none. Created with the managed-by label when missing.",
	})
	registerK8sInt(KeyK8sMaxReplicas, "APP_K8S_MAX_REPLICAS", "20", "Kubernetes replica cap",
		"Most replicas one deploy request may ask for.", 1, 1000)
	registerK8sInt(KeyK8sMaxEnvVars, "APP_K8S_MAX_ENV_VARS", "64", "Kubernetes env variable cap",
		"Most environment variables one deploy request may carry.", 0, 1000)
	Register(Definition{
		Key: KeyK8sAllowedNamespaces, Category: cat, Kind: KindString, Default: "", Env: "APP_K8S_ALLOWED_NAMESPACES", Apply: ApplyLive,
		CheckValue: func(v string) error {
			for _, ns := range ParseK8sNamespaces(v) {
				if !k8sDNSLabel.MatchString(ns) {
					return fmt.Errorf("%q is not a lowercase DNS label", ns)
				}
			}
			return nil
		},
		Title:       "Kubernetes allowed existing namespaces",
		Description: "Comma separated namespaces a deploy may use although Levelrail did not create them. The default namespace is always allowed. Empty by default.",
	})
	boolDef(KeyK8sAllowUnverifiedHost, "APP_K8S_ALLOW_UNVERIFIED_HOSTS", "Kubernetes unverified ingress hosts",
		"Lets a deploy that sets skip_host_check proceed when the cluster refuses to list Ingresses, so host ownership cannot be verified.", RiskWeakensSecurity)
	boolDef(KeyK8sAllowClusterAdmin, "APP_K8S_ALLOW_CLUSTER_ADMIN", "Kubernetes cluster-admin credentials",
		"Lets a connect request that sets allow_cluster_admin store a credential with wildcard access to the whole cluster. Refused by default; create a namespaced Role with the CLI command clusters rbac instead.", RiskWeakensSecurity)
	boolDef(KeyK8sLocalClustersOn, "APP_K8S_LOCAL_CLUSTERS_ENABLED", "Kubernetes local clusters",
		"Lets root connect a cluster as kind local, whose API server may sit on a loopback or private address (kind, k3d, k3s on this host). Experimental. Off by default.", RiskWeakensSecurity)
	boolDefOn(KeyK8sEKSEnabled, "APP_K8S_EKS_ENABLED", "Amazon EKS clusters",
		"Lets root connect an Amazon EKS cluster with an AWS access key, signing short lived tokens inside Levelrail. Needs k8s.clusters_enabled. On by default.")
	boolDef(KeyK8sEKSAnyHost, "APP_K8S_EKS_ANY_SERVER_HOST", "EKS any server host",
		"Lets an Amazon EKS cluster use an API server host that does not end in eks.amazonaws.com, so signed tokens can reach other hosts. Off by default.", RiskWeakensSecurity)
	boolDefOn(KeyK8sGKEEnabled, "APP_K8S_GKE_ENABLED", "Google GKE clusters",
		"Lets root connect a Google GKE cluster with a service account key, minting short lived access tokens inside Levelrail. Needs k8s.clusters_enabled. On by default.")
	boolDef(KeyK8sGKEAnyHost, "APP_K8S_GKE_ANY_SERVER_HOST", "GKE any server host",
		"Lets a Google GKE cluster use an API server that is neither a gke.goog name nor an IP address, so access tokens can reach other hosts. Off by default.", RiskWeakensSecurity)
	boolDefOn(KeyK8sAKSEnabled, "APP_K8S_AKS_ENABLED", "Azure AKS clusters",
		"Lets root connect an Azure AKS cluster with a Microsoft Entra ID service principal, minting short lived tokens inside Levelrail. Needs k8s.clusters_enabled. On by default.")
	boolDef(KeyK8sAKSAnyHost, "APP_K8S_AKS_ANY_SERVER_HOST", "AKS any server host",
		"Lets an Azure AKS cluster use an API server host that does not end in azmk8s.io, so access tokens can reach other hosts. Off by default.", RiskWeakensSecurity)
	boolDefOn(KeyK8sEnvAsSecret, "APP_K8S_ENV_AS_SECRET", "Kubernetes env as Secret",
		"Writes deploy environment variables into a Secret Levelrail owns and reads them with envFrom, instead of plain values in the Deployment. On by default.")
	boolDefOn(KeyK8sAppTargetEnabled, "APP_K8S_APP_TARGET_ENABLED", "Kubernetes app targets",
		"Lets root create and update apps that deploy to a connected Kubernetes cluster and list under a Kubernetes category. On by default.")
	boolDef(KeyK8sClusterAgentOn, "APP_K8S_CLUSTER_AGENT_ENABLED", "Kubernetes clusters behind a firewall",
		"Lets root connect a cluster through an outbound agent that runs inside it, so the API server needs no inbound port. Needs k8s.clusters_enabled and k8s.cluster_agent_image. Experimental and not yet proven on a real cluster. Off by default.", RiskNormal)
	Register(Definition{
		Key: KeyK8sClusterAgentImage, Category: cat, Kind: KindString, Default: "", Env: "APP_K8S_CLUSTER_AGENT_IMAGE", Apply: ApplyLive,
		CheckValue: func(v string) error {
			if v != "" && !clusterAgentImageRe.MatchString(v) {
				return fmt.Errorf("must be empty or an image reference pinned by digest, such as registry.example/agent@sha256:<64 hex>")
			}
			return nil
		},
		Title: "Kubernetes cluster agent image", Description: "Digest pinned image reference the cluster agent manifest runs. Empty by default, which refuses connecting an agent cluster until an operator sets it.",
	})
	Register(Definition{
		Key: KeyK8sK3sVersion, Category: cat, Kind: KindString, Default: "v1.31.4+k3s1", Env: "APP_K8S_K3S_VERSION", Apply: ApplyLive,
		CheckValue: func(v string) error {
			if !k3sVersionRe.MatchString(v) {
				return fmt.Errorf("must look like v1.31.4+k3s1")
			}
			return nil
		},
		Title: "k3s version for the local install plan", Description: "The k3s release the printed install plan pins, such as v1.31.4+k3s1. Nothing is installed by Levelrail.",
	})
	registerK8sQuantity(KeyK8sMaxCPU, "APP_K8S_MAX_CPU", "4", "Kubernetes CPU cap per deploy",
		"Largest CPU limit a deploy may ask for, as a Kubernetes quantity such as 2 or 500m.")
	registerK8sQuantity(KeyK8sMaxMemory, "APP_K8S_MAX_MEMORY", "8Gi", "Kubernetes memory cap per deploy",
		"Largest memory limit a deploy may ask for, as a Kubernetes quantity such as 2Gi.")
	registerK8sInt(KeyK8sReadinessPeriod, "APP_K8S_READINESS_PERIOD_SECONDS", "10", "Kubernetes readiness probe period",
		"Seconds between readiness probe calls on a deploy that sets a readiness path.", 1, 300)
	registerK8sInt(KeyK8sMaxEnvValueBytes, "APP_K8S_MAX_ENV_VALUE_BYTES", "4096", "Kubernetes env value size cap",
		"Longest value, in bytes, one deploy environment variable may carry.", 1, 1<<20)
	registerK8sInt(KeyK8sRunAsUser, "APP_K8S_RUN_AS_USER", "10001", "Kubernetes non-root user id",
		"User id forced on containers so they never run as root unless a deploy sets allow_root.", 1, 2147483647)
	registerK8sInt(KeyK8sWorkloadsPageSize, "APP_K8S_WORKLOADS_PAGE_SIZE", "100", "Kubernetes other workloads page size",
		"Default and largest number of Deployments Levelrail did not create that one cluster workloads request lists.", 1, 500)
}

var (
	clusterAgentImageRe = regexp.MustCompile(`^[a-z0-9][a-zA-Z0-9._:/-]{0,200}@sha256:[0-9a-f]{64}$`)
	k3sVersionRe        = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+\+k3s[0-9]+$`)
	k8sDNSLabel         = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
	k8sQuantity         = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?(m|k|M|G|T|Ki|Mi|Gi|Ti)?$`)
)

// ParseK8sNamespaces splits a comma list, dropping blanks.
func ParseK8sNamespaces(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ValidK8sQuantity reports whether v is a plain Kubernetes resource quantity.
func ValidK8sQuantity(v string) bool { return k8sQuantity.MatchString(v) }

func registerK8sQuantity(key, env, def, title, desc string) {
	Register(Definition{
		Key: key, Category: CategoryExperimental, Kind: KindString, Default: def, Env: env, Apply: ApplyLive,
		CheckValue: func(v string) error {
			if !ValidK8sQuantity(v) {
				return fmt.Errorf("must be a Kubernetes quantity such as 100m or 128Mi")
			}
			return nil
		},
		Title: title, Description: desc,
	})
}

func registerK8sInt(key, env, def, title, desc string, lo, hi int) {
	registerLimit(Definition{
		Key: key, Category: CategoryExperimental, Default: def, Env: env, Apply: ApplyLive,
		Title: title, Description: desc,
	}, lo, hi)
}
