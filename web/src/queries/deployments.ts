// Cross-app deployments: GET /api/v1/deployments (cursor paginated),
// /deployments/summary and the per-app cancel endpoint. Live patching of
// these caches lives in hooks/useDeploymentsStream.ts.

import {
  infiniteQueryOptions,
  queryOptions,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  Deployment,
  DeploymentListPage,
  DeploymentsSummary,
} from '../types/deployment'
import {
  serverFilters,
  toApiParams,
  type DeploymentFilters,
} from '../lib/deploymentFilters'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { getEnvironmentScope } from '../lib/environmentScope'
import { getProjectScope } from '../lib/projectScope'
import { applyTriggerDeployResult, triggerDeploy } from './deploys'
import type { TriggerDeployResult } from './deploys'
import { fetchInit } from '../lib/fetchPriority'
import { postJson } from './deployControl'
import { appKeys } from './apps'
import { deployAttemptKeys } from './deployAttempts'
import { readSignal } from '../lib/apiRequest'

export const PAGE_SIZE = 50
export const LANE_LIMIT = 50
const LOG_TAIL_LINES = 12

export const deploymentKeys = {
  all: ['deployments'] as const,
  lists: () => [...deploymentKeys.all, 'list'] as const,
  list: (f: DeploymentFilters, project = '') =>
    project === ''
      ? ([...deploymentKeys.lists(), serverFilters(f)] as const)
      : ([...deploymentKeys.lists(), serverFilters(f), { project }] as const),
  lane: () => [...deploymentKeys.all, 'lane'] as const,
  summary: () => [...deploymentKeys.all, 'summary'] as const,
  recent: () => [...deploymentKeys.all, 'recent'] as const,
  logTail: (app: string, id: string) =>
    [...deploymentKeys.all, 'log-tail', app, id] as const,
}

async function getJson<T>(
  url: string,
  what: string,
  init?: RequestInit,
): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as T
}

export function fetchDeploymentPage(
  filters: DeploymentFilters,
  cursor: string,
  project = '',
  signal?: AbortSignal,
): Promise<DeploymentListPage> {
  const params = toApiParams(filters, cursor, PAGE_SIZE, project)
  return getJson<DeploymentListPage>(
    `/api/v1/deployments?${params.toString()}`,
    'list deployments',
    { signal: readSignal(signal) },
  )
}

export function deploymentsInfiniteOptions(base: DeploymentFilters) {
  const filters = base.environment
    ? base
    : { ...base, environment: getEnvironmentScope() }
  const project = getProjectScope()
  return infiniteQueryOptions({
    queryKey: deploymentKeys.list(filters, project),
    queryFn: ({ signal, pageParam }) =>
      fetchDeploymentPage(filters, pageParam, project, signal),
    initialPageParam: '',
    getNextPageParam: (last) => last.next_cursor || undefined,
  })
}

export function deploymentsLaneOptions() {
  return queryOptions({
    queryKey: deploymentKeys.lane(),
    queryFn: async (ctx): Promise<Deployment[]> => {
      const params = new URLSearchParams({
        status: 'building,queued',
        limit: String(LANE_LIMIT),
      })
      const page = await getJson<DeploymentListPage>(
        `/api/v1/deployments?${params.toString()}`,
        'list building deployments',
        fetchInit(ctx),
      )
      return page.items
    },
  })
}

export function deploymentsSummaryOptions() {
  // Same scope as the list, so the header counts describe the rows below it.
  const environment = getEnvironmentScope()
  const project = getProjectScope()
  const params = new URLSearchParams()
  if (environment) params.set('environment', environment)
  if (project) params.set('project', project)
  const qs = params.toString()
  return queryOptions({
    queryKey: [...deploymentKeys.summary(), { environment, project }] as const,
    queryFn: (ctx) =>
      getJson<DeploymentsSummary>(
        `/api/v1/deployments/summary${qs ? `?${qs}` : ''}`,
        'deployments summary',
        fetchInit(ctx),
      ),
  })
}

export function deploymentsRecentOptions(limit: number) {
  const environment = getEnvironmentScope()
  const project = getProjectScope()
  const params = new URLSearchParams({ limit: String(limit) })
  if (environment) params.set('environment', environment)
  if (project) params.set('project', project)
  return queryOptions({
    queryKey: [...deploymentKeys.recent(), { environment, project }] as const,
    queryFn: async (ctx): Promise<Deployment[]> => {
      const page = await getJson<DeploymentListPage>(
        `/api/v1/deployments?${params.toString()}`,
        'list recent deployments',
        fetchInit(ctx),
      )
      return Array.isArray(page.items) ? page.items : []
    },
    staleTime: 30_000,
  })
}

export function parseLogTail(text: string, lines = LOG_TAIL_LINES): string[] {
  return text
    .split('\n')
    .map((l) => l.trimEnd())
    .filter((l) => l !== '')
    .slice(-lines)
}

export function deploymentLogTailOptions(app: string, id: string) {
  return queryOptions({
    queryKey: deploymentKeys.logTail(app, id),
    queryFn: async ({ signal }): Promise<string[]> => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(app)}/deploys/${encodeURIComponent(id)}/logs/download`,
        { signal: readSignal(signal) },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          `fetch deploy log failed: ${String(res.status)}`,
        )
      }
      return parseLogTail(await res.text())
    },
    staleTime: 60_000,
    retry: false,
  })
}

export function deployLogsPath(d: Pick<Deployment, 'app' | 'id'>) {
  return {
    to: '/apps/$name/deploys/$deployId/logs' as const,
    params: { name: d.app, deployId: d.id },
  }
}

export async function cancelDeployment(d: Deployment): Promise<void> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(d.app)}/deploys/${encodeURIComponent(d.id)}/cancel`,
    { method: 'POST' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `cancel deploy failed: ${String(res.status)}`,
      ),
    )
  }
}

export function rollbackToDeployment(
  d: Pick<Deployment, 'app' | 'id'>,
): Promise<TriggerDeployResult> {
  return postJson<TriggerDeployResult>(
    `/api/v1/apps/${encodeURIComponent(d.app)}/deploys/${encodeURIComponent(d.id)}/rollback`,
    { confirm: true },
    'roll back deploy',
  )
}

export interface DeployImageInput {
  app: string
  image: string
}

export function useDeploymentMutations() {
  const qc = useQueryClient()
  const refresh = (app: string) => {
    void qc.invalidateQueries({ queryKey: deploymentKeys.all })
    void qc.invalidateQueries({ queryKey: deployAttemptKeys.list(app) })
    void qc.invalidateQueries({ queryKey: appKeys.detail(app) })
  }
  const deployImage = useMutation({
    mutationFn: ({ app, image }: DeployImageInput) =>
      triggerDeploy(app, { image, confirm: true }),
    onSuccess: (_r, v) => {
      refresh(v.app)
    },
  })
  const cancel = useMutation({
    mutationFn: cancelDeployment,
    onSettled: (_r, _e, d) => {
      refresh(d.app)
    },
  })
  const rollback = useMutation({
    mutationFn: rollbackToDeployment,
    onSuccess: (result, d) => {
      applyTriggerDeployResult(qc, d.app, result)
      refresh(d.app)
    },
    onError: (_e, d) => {
      refresh(d.app)
    },
  })
  return { deployImage, cancel, rollback }
}
