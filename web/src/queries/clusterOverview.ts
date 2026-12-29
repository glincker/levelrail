// Read-only fan-out over the connected clusters for dashboard widgets; keys match clusters.ts so the cache is shared.
import { useQueries, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { clusterKeys, clustersQueryOptions } from './clusters'
import type {
  Cluster,
  ClusterHealth,
  ClusterNode,
  ClusterWorkloadPage,
  K8sDeployment,
  K8sRolloutHistory,
} from '../types/clusters'
import { readSignal } from '../lib/apiRequest'

const REFRESH_MS = Number(import.meta.env.VITE_K8S_WIDGET_REFRESH_MS) || 30000

async function getJson<T>(
  url: string,
  what: string,
  signal?: AbortSignal,
): Promise<T> {
  const res = await fetch(url, { signal: readSignal(signal) })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as T
}

const base = (name: string) => `/api/v1/clusters/${encodeURIComponent(name)}`

export function useClusterOverviewList() {
  return useQuery({ ...clustersQueryOptions(), refetchInterval: REFRESH_MS })
}

export function useAllClusterHealth(clusters: readonly Cluster[]) {
  return useQueries({
    queries: clusters.map((c) => ({
      queryKey: clusterKeys.health(c.name),
      retry: false,
      refetchInterval: REFRESH_MS,
      queryFn: ({ signal }) =>
        getJson<ClusterHealth>(
          `${base(c.name)}/health`,
          'cluster health',
          signal,
        ),
    })),
  })
}

export function useAllClusterNodes(clusters: readonly Cluster[]) {
  return useQueries({
    queries: clusters.map((c) => ({
      queryKey: clusterKeys.nodes(c.name),
      retry: false,
      refetchInterval: REFRESH_MS,
      queryFn: async ({ signal }) =>
        (
          await getJson<{ nodes: ClusterNode[] }>(
            `${base(c.name)}/nodes`,
            'list nodes',
            signal,
          )
        ).nodes,
    })),
  })
}

// First page only: enough for a state split without walking a large cluster.
export function useAllClusterWorkloads(clusters: readonly Cluster[]) {
  return useQueries({
    queries: clusters.map((c) => ({
      queryKey: [...clusterKeys.all, 'workloads-first', c.name],
      retry: false,
      refetchInterval: REFRESH_MS,
      queryFn: ({ signal }) =>
        getJson<ClusterWorkloadPage>(
          `${base(c.name)}/workloads`,
          'list workloads',
          signal,
        ),
    })),
  })
}

export function useAllClusterDeployments(clusters: readonly Cluster[]) {
  return useQueries({
    queries: clusters.map((c) => ({
      queryKey: clusterKeys.deployments(c.name),
      retry: false,
      refetchInterval: REFRESH_MS,
      queryFn: async ({ signal }) =>
        (
          await getJson<{ deployments: K8sDeployment[] }>(
            `${base(c.name)}/deployments`,
            'list deployments',
            signal,
          )
        ).deployments,
    })),
  })
}

export interface RolloutRef {
  cluster: string
  app: string
}

export function useRolloutHistories(refs: readonly RolloutRef[]) {
  return useQueries({
    queries: refs.map((r) => ({
      queryKey: clusterKeys.rollout(r.cluster, r.app),
      retry: false,
      refetchInterval: REFRESH_MS,
      queryFn: ({ signal }) =>
        getJson<K8sRolloutHistory>(
          `${base(r.cluster)}/deployments/${encodeURIComponent(r.app)}/rollout/history`,
          'rollout history',
          signal,
        ),
    })),
  })
}
