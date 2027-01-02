---
title: "Connect and deploy to an existing Kubernetes cluster"
sidebarTitle: "Kubernetes clusters"
description: "Connect a Kubernetes cluster you already run, deploy a public image to it, and read status and logs from Levelrail. Experimental and off by default."
"og:url": "https://docs.levelrail.com/kubernetes-clusters"
---

Levelrail can connect a Kubernetes cluster you already run and deploy a container image to it. This feature is experimental and off by default. It adds a second deploy target next to the single-server Docker runtime and does not replace it.

## How do I turn it on?

The runtime setting `k8s.clusters_enabled` is on by default (since 1.5.19). Turn it off to hide the feature; it applies without a restart. On installs that already stored a value, the stored value wins.

```bash
lrail settings runtime set k8s.clusters_enabled false
```

You can also use Settings > Runtime settings, Experimental card. While it is off, the cluster API refuses requests with `kubernetes clusters are off; enable the runtime setting k8s.clusters_enabled`, and the Clusters page in the dashboard shows "Kubernetes clusters are off". All cluster routes are root only. Every `k8s.*` setting is listed in [Runtime settings](/runtime-settings).

## How do I connect a cluster?

Use `levelrail-cli clusters connect` with either a kubeconfig or a server URL plus a service-account token. The cluster name must be lowercase letters, digits and dashes, up to 63 characters.

```bash
levelrail-cli clusters connect prod --kubeconfig ./kubeconfig.yaml --context prod-admin
levelrail-cli clusters connect prod --server https://203.0.113.10:6443 --token-file ./sa.token --ca-file ./ca.pem
```

Credentials come from a file, or `-` for stdin, never from an argument. Only one input can read stdin. The dashboard offers the same two methods under Clusters, Connect a cluster: "Kubeconfig" and "Server and token".

Connecting checks the credential and stores it. It does not deploy anything. To check the connection again, run a read-only test:

```bash
levelrail-cli clusters test prod
```

The output looks like `ok=true class=ok cluster_admin=false`.

If connecting is refused because a setting is off, the connect form offers **Turn on** for that setting, then you can try again.

## Connect an Amazon EKS cluster

This is experimental and untested against a real EKS cluster. It needs `k8s.clusters_enabled` and the extra runtime setting `k8s.eks_enabled` (on by default, applies without a restart). While it is off, an EKS connect is refused with the code `k8s_eks_disabled`.

Levelrail signs the EKS login token itself with an AWS access key. It runs no `aws` or exec plugin and reads no file from its own host. You send the region, the EKS cluster name, the API server URL, the cluster CA and the access key. The secret access key and any session token come from a file or stdin, never from an argument value.

```bash
levelrail-cli clusters connect prod-eks --eks --region eu-west-1 --eks-cluster prod \
  --server https://ABCDEF.gr7.eu-west-1.eks.amazonaws.com --ca-file ./eks-ca.pem \
  --aws-key-id AKIAEXAMPLEKEYID --aws-secret-file ./aws-secret.txt
```

Add `--aws-session-file FILE` for temporary credentials. Take the server URL and the CA from `aws eks describe-cluster` (the endpoint and `certificateAuthority.data`, decoded). The AWS identity is stored sealed with the other cluster credentials, never logged and never returned by the API.

What you must grant in AWS:

- The IAM user or role behind the key needs no IAM policy for the token itself, because the token only proves who you are. Create an access key for a dedicated, least privilege IAM principal.
- Map that principal to Kubernetes, either with an EKS access entry (`aws eks create-access-entry`, then associate an access policy scoped to one namespace) or, on older clusters, with an `aws-auth` ConfigMap `mapUsers` or `mapRoles` entry that points to a Kubernetes group or user.
- Bind that Kubernetes user or group to the namespaced Role from `levelrail-cli clusters rbac --namespace levelrail-managed`. The same cluster-admin refusal applies as for other clusters.

A token is valid for 60 seconds and Levelrail reuses it until 30 seconds before it expires. The server host must end in `eks.amazonaws.com` or `eks.amazonaws.com.cn` so a signed token never reaches another host; the runtime setting `k8s.eks_any_server_host` (off by default, weakens security) lifts that. `--local` and `--context` do not apply to EKS. An EKS connect must be kind remote, and the API server address goes through the same egress guard as any remote cluster.

## Connect a Google GKE cluster

This is experimental and untested against a real GKE cluster. It needs `k8s.clusters_enabled` and the extra runtime setting `k8s.gke_enabled` (on by default, applies without a restart). While it is off, a GKE connect is refused with the code `k8s_gke_disabled`.

Levelrail mints the access token itself from a Google service account key. It runs no `gcloud` or exec plugin and reads no file from its own host. It signs a short JWT (RS256) with the key's private key and exchanges it at `https://oauth2.googleapis.com/token` for an access token with the `cloud-platform` scope (the scope GKE accepts for API server access; a narrower one is unverified, so it is not offered). The token endpoint is pinned: a key that names another `token_uri` is refused, and redirects are never followed. Tokens are cached until 60 seconds before they expire.

```bash
levelrail-cli clusters connect prod-gke --gke \
  --server https://34.120.0.10 --ca-file ./gke-ca.pem --gcp-key-file ./sa-key.json
```

Take the endpoint and the CA from `gcloud container clusters describe CLUSTER --location LOC` (`endpoint` and `masterAuth.clusterCaCertificate`, base64 decoded). The key JSON comes from a file or stdin, never from an argument value. It is stored sealed with the other cluster credentials, reduced to the fields needed to sign, never logged and never returned by the API.

What you must set up in Google Cloud:

- Create a dedicated service account (`gcloud iam service-accounts create levelrail-deploy`) and a key for it (`gcloud iam service-accounts keys create sa-key.json --iam-account levelrail-deploy@PROJECT.iam.gserviceaccount.com`). Keep the key file out of version control and rotate it.
- Grant the account `roles/container.clusterViewer` on the project so it can authenticate to the cluster, and nothing broader. Day to day permissions come from Kubernetes RBAC, not from IAM.
- Bind that service account's email as a `User` subject to the namespaced Role from `levelrail-cli clusters rbac --namespace levelrail-managed`. Avoid `roles/container.admin` or `roles/container.developer`: the same cluster-admin refusal applies as for other clusters.

GKE endpoints are often raw public IP addresses, so the server host rule is wider than for EKS: the host must end in `.gke.goog` or be an IP address, and either way the API server address goes through the same egress guard as any remote cluster (private and loopback addresses need the usual settings, metadata and link-local are always refused). Another host name needs the runtime setting `k8s.gke_any_server_host` (off by default, weakens security). `--local` and `--context` do not apply to GKE. A GKE connect must be kind remote. Disconnecting a cluster drops its cached token.

## Connect an Azure AKS cluster

This is experimental and untested against a real AKS cluster. It needs `k8s.clusters_enabled` and the extra runtime setting `k8s.aks_enabled` (on by default, applies without a restart). While it is off, an AKS connect is refused with the code `k8s_aks_disabled`.

Levelrail mints the access token itself from a Microsoft Entra ID service principal. It runs no `az`, `kubelogin` or exec plugin and reads no file from its own host. It runs the OAuth2 client-credentials grant against `https://login.microsoftonline.com/TENANT/oauth2/v2.0/token` with the scope `6dae42f8-4368-4678-94ff-3960e28e3630/.default`, which is the well known application id of the AKS Entra server application, the audience AKS accepts. The login host is pinned, the tenant must be a GUID or a verified domain name (anything else is refused before any request), redirects are never followed, no proxy is used, responses are size capped and error bodies are never echoed. Tokens are cached until 60 seconds before they expire. Sovereign cloud login hosts (such as the US government or China ones) are not supported yet, so only public cloud tenants can sign in.

```bash
levelrail-cli clusters connect prod-aks --aks \
  --server https://prod-dns-1a2b3c.hcp.westeurope.azmk8s.io:443 --ca-file ./aks-ca.pem \
  --azure-tenant 11111111-2222-3333-4444-555555555555 \
  --azure-client-id aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee --azure-secret-file ./sp-secret.txt
```

Take the server and CA from `az aks show` or the cluster kubeconfig (`server` and `certificate-authority-data`, base64 decoded). The client secret comes from a file or stdin, never from an argument value. It is stored sealed with the other cluster credentials, never logged and never returned by the API. The tenant and client id are stored sealed too but are not secret.

What you must set up in Azure:

- Microsoft Entra ID integration must be enabled on the cluster (AKS-managed Entra ID, `az aks update --enable-aad`). Local accounts and legacy client-based integration do not accept these tokens.
- Create a dedicated service principal (`az ad sp create-for-rbac --name levelrail-deploy --skip-assignment`) and keep its client secret out of version control. Rotate it before it expires.
- Grant it the Azure role `Azure Kubernetes Service RBAC Cluster User` or `Azure Kubernetes Service Cluster User Role` on the cluster, which only lets it sign in. Day to day permissions come from Kubernetes RBAC, not from Azure roles.
- Bind the service principal as a `User` subject (its object id with Entra ID integration) to the namespaced Role from `levelrail-cli clusters rbac --namespace levelrail-managed`. Avoid the Azure Kubernetes Service RBAC Admin or Cluster Admin roles: the same cluster-admin refusal applies as for other clusters.

The server host must end in `.azmk8s.io` (or the sovereign forms `.azmk8s.us` and `.chinacloudapi.cn`), so a token never reaches another host. Another host name needs the runtime setting `k8s.aks_any_server_host` (off by default, weakens security). The API server address goes through the same egress guard as any remote cluster. `--local` and `--context` do not apply to AKS, and an AKS connect must be kind remote. Disconnecting a cluster drops its cached token.

## What kubeconfig content is accepted?

Only a kubeconfig whose context carries a token or an embedded client certificate and key, with an embedded CA when one is needed. Levelrail never reads files from its own host on behalf of a kubeconfig, so entries that point to files or run programs are refused.

The refused fields are: `certificate-authority` (file path), `insecure-skip-tls-verify`, `proxy-url`, `tokenFile`, `client-certificate` and `client-key` (file paths), `exec`, `auth-provider`, basic auth, and impersonation. Use `certificate-authority-data`, `client-certificate-data` and `client-key-data` instead. The kubeconfig size is capped by `k8s.kubeconfig_max_bytes` (65536 bytes by default).

## What permissions does Levelrail need on the cluster?

A ServiceAccount limited to one namespace is enough to deploy. Print the manifests with `clusters rbac` and apply them with your own tooling.

```bash
levelrail-cli clusters rbac --namespace levelrail-managed
```

This prints a ServiceAccount, a Role and a RoleBinding in that namespace. The Role allows get, list, watch, create, update, patch and delete on `deployments`, `services`, `ingresses`, `pods`, `pods/log` and `secrets` in the API groups `""`, `apps` and `networking.k8s.io`. Use `--service-account NAME` to change the account and Role name (default `levelrail`).

Listing nodes and namespaces needs cluster-scope reads, which that Role does not grant. Add `--cluster-read` to also print a read-only ClusterRole and ClusterRoleBinding for `nodes`, `namespaces` and `ingresses` (the last lets a deploy with `--host` check that no other ingress claims the host):

```bash
levelrail-cli clusters rbac --namespace levelrail-managed --cluster-read
```

Listing other workloads cluster wide needs `get` and `list` on `deployments` in the `apps` group, which `--cluster-read` does not grant. Add `--workloads` to print a separate read-only ClusterRole and ClusterRoleBinding (`levelrail-workloads-read`, bound to the same ServiceAccount) for exactly that. A filtered list (`clusters workloads NAME --namespace NS`) in the Role's own namespace works without it. The flags combine:

```bash
levelrail-cli clusters rbac --namespace levelrail-managed --cluster-read --workloads
```

This role is opt-in on purpose. A Deployment spec can contain env values, possibly secrets, so the credential can read every one of them in the cluster. Levelrail itself decodes only the name, namespace, replicas, images and ready counts.

Create the service account token yourself and pass it with `--token-file`.

## Why was my cluster-admin credential refused?

Connecting checks the credential and refuses one that is effectively cluster-admin (wildcard verbs on all resources and API groups). The same refusal applies when the check cannot be completed. To connect anyway, turn on `k8s.allow_cluster_admin` and pass `--allow-cluster-admin`:

```bash
levelrail-cli settings runtime set k8s.allow_cluster_admin true
levelrail-cli clusters connect prod --kubeconfig ./kubeconfig.yaml --allow-cluster-admin
```

Both are needed. Weakening the setting asks for confirmation, and the connect is recorded in the audit log as a cluster-admin override. A namespaced Role from `clusters rbac` is the recommended path.

## Can I connect a local or private cluster?

Yes, once root turns on the experimental runtime setting `k8s.local_clusters_enabled` (on by default, applies without a restart). While it is off, connecting with `--local` is refused with the code `k8s_local_clusters_disabled`. Then mark the cluster as local with `--local`. A local cluster (a Kind or k3d cluster on this host, or an API server on a private address) may use a loopback or private API server address, for that cluster only. Every other cluster keeps the default refusal, and metadata and link-local addresses are always refused.

```bash
levelrail-cli clusters connect dev --local --kubeconfig ./kind-kubeconfig.yaml
```

The `kind` field on a cluster is `remote` (the default) or `local`. `agent` is reserved and refused for now. `clusters list` shows the kind. Redirects from the API server are never followed.

The runtime setting `k8s.allow_private_api` still exists. It opens private and loopback addresses for every cluster at once, so prefer `--local` for a single cluster.

## What can I do after connecting?

You can inspect the cluster, deploy a public image, watch its status, read logs and remove the app. In the dashboard these are on the Clusters page and the cluster detail page. The CLI commands are:

```bash
levelrail-cli clusters list
levelrail-cli clusters show prod
levelrail-cli clusters health prod
levelrail-cli clusters nodes prod
levelrail-cli clusters namespaces prod
levelrail-cli clusters deployments prod
levelrail-cli clusters status prod web
levelrail-cli clusters logs prod web --tail 100
levelrail-cli clusters rollout history prod web
levelrail-cli clusters rollout undo prod web --revision 2 --yes
levelrail-cli clusters remove prod web --yes
levelrail-cli clusters disconnect prod
```

`nodes` shows readiness, roles and kubelet version. `status` shows rollout state, conditions, pods and the ingress address. `logs` reads the first running pod of the app unless you pass `--pod`; the line count is capped by `k8s.log_tail_lines_max` (500 by default). Without `--yes`, `remove` only previews. With it, Levelrail deletes the app's Deployment, Service and Ingress and leaves the namespace. Only objects Levelrail created are touched. `rollout history` lists the ReplicaSet revisions the cluster still keeps (revision, image, created, ready replicas, current). `rollout undo` patches the Deployment template back to one of them, copying only the containers (image, command, args, env, ports, resources, probes), image pull secrets and our env marker. It refuses a revision the cluster has already pruned, is refused during an emergency lock or a freeze window, and needs the `replicasets` permission from `clusters rbac`. Without `--yes` it only previews. Every verb accepts `--json`.

`clusters health` (and `clusters show`) print the API server version, the node count and how many nodes are ready. The same data is at `GET /api/v1/clusters/{name}/health` as `server_version`, `node_count`, `nodes_ready`, `ready_ratio` and `healthy`. It needs permission to list nodes, see `clusters rbac --cluster-read`.

### Other workloads

`clusters workloads NAME` lists the Deployments in the cluster that Levelrail did not deploy (no `app.kubernetes.io/managed-by=levelrail` label), read-only. Each row shows the namespace, name, first container image, and ready and desired replicas; env, command, args, labels and annotations are never decoded or returned. Every namespace is listed, `kube-system` included; pass `--namespace NS` to narrow it. Pages hold up to `k8s.workloads_page_size` (100 by default, at most 500) rows; when a page is truncated the CLI prints the `--continue` token for the next one. The API is `GET /api/v1/clusters/{name}/workloads?namespace=&limit=&continue=`, and the cluster page in the dashboard shows the same list in its "Other workloads in this cluster" card. There is no adopt or manage action.

Listing every namespace needs the opt-in ClusterRole from `clusters rbac --workloads` (see [What permissions does Levelrail need on the cluster?](#what-permissions-does-levelrail-need-on-the-cluster)); without it the cluster refuses the read and the error names that flag. A Deployment spec can contain env values, possibly secrets, so that role lets the stored credential read them, while Levelrail itself decodes only name, namespace, replicas, images and ready counts. Through the agent relay (k8srelay) the cluster wide list stays refused: an agent cluster sees only its own namespaces.

## How do I deploy an app?

Run `clusters deploy` with an app name, a public image and the container port.

```bash
levelrail-cli clusters deploy prod --app web --image nginx:1.27 --port 80 --replicas 2 --host web.example.com --namespace levelrail-managed
```

Add `--cpu-request 100m` and `--memory-request 128Mi` to set what the pod reserves.

Flags: `--app`, `--image` and `--port` are required. `--replicas`, `--host`, `--namespace`, `--env-file FILE` (KEY=VALUE lines, or `-` for stdin, values never printed), `--readiness-path PATH`, `--cpu`, `--memory` and `--allow-root` are optional. The dashboard form has the same fields.

What Levelrail creates and enforces:

- A Deployment and a Service, plus an Ingress when you set a host. All carry the `app.kubernetes.io/managed-by` label.
- The default namespace is `levelrail-managed` (`k8s.default_namespace`). To use a namespace Levelrail did not create, list it in `k8s.allowed_namespaces`.
- CPU and memory requests and limits on every container, from `k8s.cpu_request`, `k8s.cpu_limit`, `k8s.memory_request` and `k8s.memory_limit`.
- Containers run as user 10001 (`k8s.run_as_user`) with all capabilities dropped. `--allow-root` lets the image run as its own user and adds back minimal capabilities.
- Limits per request: replicas up to `k8s.max_replicas` (20), up to `k8s.max_env_vars` variables (64) of up to `k8s.max_env_value_bytes` bytes (4096).
- A host already used by an Ingress that Levelrail does not own is refused.

Environment variables are written into the Deployment as plain `env` entries. Turn on `k8s.env_as_secret` (experimental, off by default) to write them into a Secret named `APP-env` instead. The Deployment then reads it with `envFrom`, the values never appear in the Deployment, logs or API responses, and the Secret is replaced on every deploy and deleted when you remove the app or deploy without env.

`--readiness-path` adds an HTTP readiness probe on the container port, so a rollout waits until the path answers. It is polled every `k8s.readiness_period_seconds` (10). `--cpu` and `--memory` set the limits for this deploy instead of the `k8s.cpu_limit` and `k8s.memory_limit` defaults. The API also takes `cpu_request`, `cpu_limit`, `memory_request` and `memory_limit`. A request above its limit is refused, and limits above `k8s.max_cpu` (4) or `k8s.max_memory` (8Gi) are refused.

## How does this relate to the Docker runtime?

It is an additional deploy target. Apps you create the usual way still run on your own servers through the Docker runtime. A cluster deploy is a separate path: Levelrail calls the cluster API and records the deployment, and it does not move or manage your Docker apps. Disconnecting a cluster deletes the stored credential and the deployment records Levelrail kept for it. Workloads already on the cluster are not touched. To convert existing YAML into Levelrail apps instead, see [Import Kubernetes manifests](/import-kubernetes).

## How are credentials stored?

Credentials are stored in Levelrail's secrets store, which needs the secrets master key, in a per-cluster namespace. The kubeconfig is sent once and not kept locally. The cluster list, show and API responses never include credential material; they show the server, auth mode (`token` or `client_cert`), a CA fingerprint and the last check result. Connects, tests and disconnects are written to the audit log with names and hosts, not credentials. The stored CA is compared with the fingerprint taken at connect time before each use. `clusters disconnect` still works after `k8s.clusters_enabled` is turned off, so stored credentials can always be removed.

## Can a cluster deploy be a normal Levelrail app?

Yes, once root turns on the experimental runtime setting `k8s.app_target_enabled` (on by default, applies without a restart). An app can then carry a cluster target. It deploys through the same path as `clusters deploy`, and the apps list shows it under a Kubernetes category. Apps without a target behave exactly as before.

```bash
levelrail-cli apps create --name whoami --image traefik/whoami:v1.10 --port 80 --cluster dev [--cluster-namespace NS]
```

- The API field is `target`: `{"kind": "kubernetes", "cluster": "dev", "namespace": "levelrail-managed"}`. The apps list and `GET /api/v1/apps/{name}` return it; apps without one omit it.
- Only root can set a target. The cluster must exist and its last connection test must not have failed. Refusals carry the codes `k8s_app_target_disabled`, `k8s_app_target_root_only`, `k8s_app_target_cluster_unknown` and `k8s_app_target_cluster_not_connected`.
- The target is fixed at create (`k8s_app_target_immutable`). A later PUT with a new image, port, replicas, env or one domain redeploys to the cluster.
- Emergency lock, deploy freezes, deploy policy and the protected-environment gate apply, as they do for any deploy.
- Cluster apps take plain env values and one domain. Secret and vault references are refused for now (`k8s_app_target_unsupported`). Start and restart are refused too: roll out again with a new deploy.
- Deleting the app removes its objects from the cluster first. The local record stays suspended, so no container starts on this host.

## How do I install a local k3s?

Levelrail only prints the commands. It installs nothing.

```bash
levelrail-cli clusters local plan
```

The plan pins the release from the runtime setting `k8s.k3s_version`, shows how to check the installer and the release checksum, how to connect the result with `--local`, and how to uninstall. Run the commands yourself on the host.

## What is not supported yet?

- Kubeconfig entries that use files, `exec`, `auth-provider`, basic auth, impersonation, a proxy, or skipped TLS verification are refused.
- Deploys take a public registry image. References to `localhost`, `127.*` and `.local` registries are refused because a remote cluster cannot pull from them.
- The setting `k8s.in_cluster_enabled` exists for connecting the cluster Levelrail itself runs in, but this page does not cover it.

The feature itself is experimental. See [Feature status](/feature-status) for how labels are used.

## Troubleshooting

- `kubernetes clusters are off; enable the runtime setting k8s.clusters_enabled`: turn the setting on.
- `storing cluster credentials needs the secrets master key`: set up the master key. If `APP_MASTER_KEY` is set and malformed, fix it or unset it to use the key file.
- `api server address refused: private and loopback addresses need kind local or the runtime setting k8s.allow_private_api`: connect the cluster with `--local`, see the private cluster section above.
- `this credential is effectively cluster-admin ... and is refused` or `could not verify the credential is not cluster-admin`: use a namespaced Role, or the override described above.
- `k8sconn: kubeconfig field refused: exec` (or another field name): replace the entry with embedded data or a token.
- `k8sconn: context "NAME" not found`: check the `--context` value.
- `pass exactly one of --kubeconfig or --server` and `--server needs --token-file`: give one connection method.
- `a cluster with this name already exists`: pick another name or disconnect first.
- `cluster is unreachable or its credentials cannot be loaded`: run `clusters test NAME` and check the address and the token.
- `the cluster refused the stored credential: it lacks the cluster-scope permission`: add the ClusterRole the message names, from `clusters rbac --cluster-read` (nodes, namespaces) or `clusters rbac --workloads` (other workloads).
- `the namespace already exists and is not managed by levelrail; add it to k8s.allowed_namespaces to use it`: add it to the setting.
- `the namespace does not exist and the service account cannot create namespaces`: deploy into the namespace the role was made for (`clusters rbac --namespace NS`). A namespace you created by hand also needs `k8s.allowed_namespaces`, unless it is the default namespace or carries the levelrail label.
- `the host is already used by an ingress that levelrail does not own`: choose another host.
- `the host cannot be verified: levelrail needs permission to list ingresses across namespaces`: apply `clusters rbac --cluster-read`. To override, send `skip_host_check` while `k8s.allow_unverified_hosts` is on; the CLI has no flag for it.
- `an object with this name already exists in the namespace and is not managed by levelrail`: rename the app or remove the object.
- `another deploy of this app on this cluster is already running`: wait and retry.

## Clusters behind a firewall

Experimental, off by default, and not yet proven on a real cluster. A cluster whose API server accepts no inbound connection can be connected through a small agent that runs inside it and dials out to Levelrail. Levelrail stores no credential for such a cluster: the agent uses its own ServiceAccount, and the Roles you apply are the hard limit.

Requirements: the runtime settings `k8s.clusters_enabled`, `k8s.cluster_agent_enabled`, and a digest pinned `k8s.cluster_agent_image` (empty by default; connecting is refused with a clear message until a root user sets it).

```
levelrail-cli clusters connect edge --agent --namespace apps [--cluster-read] [--writes]
```

This creates a pending cluster row and prints a manifest: a Namespace, ServiceAccount, Roles scoped to the namespaces you name, and a Deployment with one replica (Recreate strategy, non-root, read-only filesystem) plus a Secret holding a single-use join token. Levelrail applies nothing. Apply it with your own kubectl before the token expires (the usual node join token lifetime). The manifest holds the token, so it is printed once and not stored. Without `--writes` the agent can only observe.

Once the agent enrolls, the cluster row records its node. That node never receives app placement, and Levelrail opens relay tunnels only to the node stored on the row. `clusters health NAME` reports `agent_connected`, `agent_version`, `agent_last_seen` and `relay_class` (ok, pending, agent_offline, agent_unsupported). Writes honor the emergency lock and deploy freezes. Remove access at any time with `kubectl delete -f` on the manifest, and `clusters disconnect NAME` to forget the row.
