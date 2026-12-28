// Fetchers and hooks for the Kubernetes cluster endpoints (internal/api/routes_k8s.go).
import { isKnownNonRoot } from '../lib/rootAccess'
import {
  infiniteQueryOptions,
  queryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type {
  AddPullSecretInput,
  AgentConnectInput,
  AgentConnectResult,
  PullSecret,
  Cluster,
  ClusterHealth,
  ClusterList,
  ClusterNamespace,
  ClusterNode,
  ClusterTestResult,
  ClusterWorkloadPage,
  ConnectClusterInput,
  DeployK8sInput,
  DeployK8sResult,
  K8sDeployment,
  K8sDeploymentStatus,
  K8sRolloutHistory,
  K8sRolloutUndoResult,
} from '../types/clusters'
import { readSignal } from '../lib/apiRequest'

export const clusterKeys = {
  all: ['clusters'] as const,
  list: () => [...clusterKeys.all, 'list'] as const,
  health: (name: string) => [...clusterKeys.all, 'health', name] as const,
  nodes: (name: string) => [...clusterKeys.all, 'nodes', name] as const,
  namespaces: (name: string) =>
    [...clusterKeys.all, 'namespaces', name] as const,
  workloads: (name: string, namespace: string) =>
    [...clusterKeys.all, 'workloads', name, namespace] as const,
  deployments: (name: string) =>
    [...clusterKeys.all, 'deployments', name] as const,
  logs: (name: string, app: string, pod: string, tail: number) =>
    [...clusterKeys.all, 'logs', name, app, pod, tail] as const,
  pullSecrets: (name: string) =>
    [...clusterKeys.all, 'pull-secrets', name] as const,
  status: (name: string, app: string) =>
    [...clusterKeys.all, 'status', name, app] as const,
  rollout: (name: string, app: string) =>
    [...clusterKeys.all, 'rollout', name, app] as const,
}

// Status polls only until the app is ready, then stops.
const STATUS_POLL_MS = Number(import.meta.env.VITE_K8S_STATUS_POLL_MS) || 4000

const root = '/api/v1/clusters'
const base = (name: string) => `${root}/${encodeURIComponent(name)}`

async function request<T>(
  url: string,
  init: RequestInit | undefined,
  what: string,
): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
  if (res.status === 204) return undefined as T
  return (await res.json().catch(() => ({}))) as T
}

// 403 means the k8s.clusters_enabled runtime setting is off; 501 means no secrets store.
export function isClustersOff(error: unknown): boolean {
  return (
    error instanceof ApiError && (error.status === 403 || error.status === 501)
  )
}

export function clustersQueryOptions() {
  return queryOptions({
    queryKey: clusterKeys.list(),
    queryFn: async ({ signal }) => {
      if (await isKnownNonRoot()) return []
      return (
        await request<ClusterList>(
          root,
          { signal: readSignal(signal) },
          'list clusters',
        )
      ).clusters
    },
    retry: false,
  })
}

export function useClusters() {
  return useQuery(clustersQueryOptions())
}

export function useClusterHealth(name: string, enabled: boolean) {
  return useQuery({
    queryKey: clusterKeys.health(name),
    enabled,
    retry: false,
    queryFn: ({ signal }) =>
      request<ClusterHealth>(
        `${base(name)}/health`,
        { signal: readSignal(signal) },
        'cluster health',
      ),
  })
}

// Connecting kind=local is refused while k8s.local_clusters_enabled is off.
export function isLocalClustersDisabled(error: unknown): boolean {
  return (
    error instanceof ApiError && error.code === 'k8s_local_clusters_disabled'
  )
}

export function isEksDisabled(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'k8s_eks_disabled'
}

export function isGkeDisabled(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'k8s_gke_disabled'
}

export function isAksDisabled(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'k8s_aks_disabled'
}

export function isAgentDisabled(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'k8s_agent_disabled'
}

export function isAgentImageUnset(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'k8s_agent_image_unset'
}

export function isAgentOffline(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'k8s_agent_offline'
}

export function useClusterNodes(name: string, enabled: boolean) {
  return useQuery({
    queryKey: clusterKeys.nodes(name),
    enabled,
    retry: false,
    queryFn: async ({ signal }) =>
      (
        await request<{ nodes: ClusterNode[] }>(
          `${base(name)}/nodes`,
          { signal: readSignal(signal) },
          'list nodes',
        )
      ).nodes,
  })
}

export function useClusterNamespaces(name: string, enabled: boolean) {
  return useQuery({
    queryKey: clusterKeys.namespaces(name),
    enabled,
    retry: false,
    queryFn: async ({ signal }) =>
      (
        await request<{ namespaces: ClusterNamespace[] }>(
          `${base(name)}/namespaces`,
          { signal: readSignal(signal) },
          'list namespaces',
        )
      ).namespaces,
  })
}

// Pages through Deployments Levelrail did not create; the server caps the page size.
export function clusterWorkloadsQueryOptions(name: string, namespace: string) {
  return infiniteQueryOptions({
    queryKey: clusterKeys.workloads(name, namespace),
    initialPageParam: '',
    retry: false,
    queryFn: ({ signal, pageParam }) => {
      const q = new URLSearchParams()
      if (namespace !== '') q.set('namespace', namespace)
      if (pageParam !== '') q.set('continue', pageParam)
      const qs = q.toString()
      return request<ClusterWorkloadPage>(
        `${base(name)}/workloads${qs === '' ? '' : `?${qs}`}`,
        { signal: readSignal(signal) },
        'list workloads',
      )
    },
    getNextPageParam: (last) =>
      last.truncated && last.continue !== '' ? last.continue : undefined,
  })
}

export function useClusterWorkloads(name: string, namespace: string) {
  return useInfiniteQuery(clusterWorkloadsQueryOptions(name, namespace))
}

export function useConnectCluster() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    // Do not keep connect variables (EKS keys) in the mutation cache.
    gcTime: 0,
    mutationFn: (input: ConnectClusterInput) =>
      request<Cluster>(
        root,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(input),
        },
        'connect cluster',
      ),
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: clusterKeys.list() }),
  })
}

// The response holds a single use join token: gcTime 0, no query key, and callers reset on settle.
export function useConnectAgentCluster() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    gcTime: 0,
    mutationFn: (input: AgentConnectInput) =>
      request<AgentConnectResult>(
        root,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(input),
          cache: 'no-store',
        },
        'connect cluster',
      ),
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: clusterKeys.list() }),
  })
}

export function useTestCluster() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (name: string) =>
      request<ClusterTestResult>(
        `${base(name)}/test`,
        { method: 'POST' },
        'test cluster',
      ),
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: clusterKeys.list() }),
  })
}

export function useDisconnectCluster() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (name: string) =>
      request<undefined>(
        base(name),
        { method: 'DELETE' },
        'disconnect cluster',
      ),
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: clusterKeys.all }),
  })
}

const appBase = (name: string, app: string) =>
  `${base(name)}/deployments/${encodeURIComponent(app)}`

export function useClusterDeployments(name: string) {
  return useQuery({
    queryKey: clusterKeys.deployments(name),
    retry: false,
    queryFn: async ({ signal }) =>
      (
        await request<{ deployments: K8sDeployment[] }>(
          `${base(name)}/deployments`,
          { signal: readSignal(signal) },
          'list deployments',
        )
      ).deployments,
  })
}

export function useDeploymentStatus(name: string, app: string) {
  return useQuery({
    queryKey: clusterKeys.status(name, app),
    retry: false,
    queryFn: ({ signal }) =>
      request<K8sDeploymentStatus>(
        appBase(name, app),
        { signal: readSignal(signal) },
        'deployment status',
      ),
    refetchInterval: (query) =>
      query.state.data?.ready === true ? false : STATUS_POLL_MS,
  })
}

export function useDeployApp(name: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (input: DeployK8sInput) =>
      request<DeployK8sResult>(
        `${base(name)}/deployments`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(input),
        },
        'deploy app',
      ),
    onSuccess: () =>
      queryClient.invalidateQueries({
        queryKey: clusterKeys.deployments(name),
      }),
  })
}

export interface DeploymentLogs {
  text: string
  truncated: boolean
}

export function useDeploymentLogs(
  name: string,
  app: string,
  pod: string,
  tail: number,
  enabled: boolean,
) {
  return useQuery({
    queryKey: clusterKeys.logs(name, app, pod, tail),
    enabled,
    retry: false,
    staleTime: 0,
    queryFn: async ({ signal }): Promise<DeploymentLogs> => {
      const qs = new URLSearchParams({ tail: String(tail) })
      if (pod) qs.set('pod', pod)
      const res = await fetch(`${appBase(name, app)}/logs?${qs.toString()}`, {
        signal: readSignal(signal),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `logs failed: ${String(res.status)}`),
        )
      }
      return {
        text: await res.text(),
        truncated: res.headers.get('X-Levelrail-Truncated') === 'true',
      }
    },
  })
}

export function useRemoveDeployment(name: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (app: string) =>
      request<{ app: string }>(
        appBase(name, app),
        { method: 'DELETE' },
        'remove deployment',
      ),
    onSuccess: () =>
      queryClient.invalidateQueries({
        queryKey: clusterKeys.deployments(name),
      }),
  })
}

export function usePullSecrets(name: string) {
  return useQuery({
    queryKey: clusterKeys.pullSecrets(name),
    retry: false,
    queryFn: async ({ signal }) =>
      (
        await request<{ pull_secrets: PullSecret[] }>(
          `${base(name)}/pull-secrets`,
          { signal: readSignal(signal) },
          'list pull secrets',
        )
      ).pull_secrets,
  })
}

export function useAddPullSecret(name: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (input: AddPullSecretInput) =>
      request<PullSecret>(
        `${base(name)}/pull-secrets`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(input),
        },
        'add pull secret',
      ),
    onSuccess: () =>
      queryClient.invalidateQueries({
        queryKey: clusterKeys.pullSecrets(name),
      }),
  })
}

export function useDeletePullSecret(name: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (secret: string) =>
      request<undefined>(
        `${base(name)}/pull-secrets/${encodeURIComponent(secret)}`,
        { method: 'DELETE' },
        'delete pull secret',
      ),
    onSuccess: () =>
      queryClient.invalidateQueries({
        queryKey: clusterKeys.pullSecrets(name),
      }),
  })
}

export function useRolloutHistory(name: string, app: string, enabled: boolean) {
  return useQuery({
    queryKey: clusterKeys.rollout(name, app),
    enabled,
    retry: false,
    queryFn: ({ signal }) =>
      request<K8sRolloutHistory>(
        `${appBase(name, app)}/rollout/history`,
        { signal: readSignal(signal) },
        'rollout history',
      ),
  })
}

export function useUndoRollout(name: string, app: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (revision: number) =>
      request<K8sRolloutUndoResult>(
        `${appBase(name, app)}/rollout/undo`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ revision }),
        },
        'rollout undo',
      ),
    onSuccess: () =>
      Promise.all([
        queryClient.invalidateQueries({
          queryKey: clusterKeys.rollout(name, app),
        }),
        queryClient.invalidateQueries({
          queryKey: clusterKeys.status(name, app),
        }),
        queryClient.invalidateQueries({
          queryKey: clusterKeys.deployments(name),
        }),
      ]),
  })
}

// 423 is the emergency lock; the revision-gone 404 carries its own code.
export function rolloutUndoProblem(
  error: unknown,
): 'locked' | 'gone' | 'current' | null {
  if (!(error instanceof ApiError)) return null
  if (error.status === 423) return 'locked'
  if (error.status === 404 && error.code === 'k8s_revision_gone') return 'gone'
  if (error.status === 409) return 'current'
  return null
}
