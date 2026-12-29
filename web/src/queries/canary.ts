// /api/v1/apps/{name}/canary (internal/api/canary.go): run a new image beside
// the app and send it a share of traffic before promoting it.

import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { appKeys } from './apps'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { methodSignal } from '../lib/apiRequest'

export interface CanaryProgress {
  stage: number
  stage_count: number
  elapsed_secs: number
  interval_secs: number
  canary_requests: number
  canary_error_rate: number
  canary_p95_ms: number
  stable_requests: number
  stable_error_rate: number
  stable_p95_ms: number
  next: string
  breaching: boolean
}

export interface CanaryOutcome {
  outcome: 'promoted' | 'aborted' | 'rolled_back' | 'build_failed'
  reason?: string
  image?: string
  at: string
}

export interface CanaryBuild {
  ref: string
  weight: number
  started_at: string
  deploy_id: string
}

/** One service of a repository that deploys several; its canary runs on the app `name`. */
export interface CanaryService {
  name: string
  service: string
  from_git: boolean
  active: boolean
  reason?: string
}

export interface Canary {
  active: boolean
  image?: string
  weight: number
  created_at?: string
  staged?: boolean
  stages?: number[]
  stage?: number
  interval_secs?: number
  max_error_rate?: number
  max_p95_ratio?: number
  status_reason?: string
  progress?: CanaryProgress
  last_outcome?: CanaryOutcome
  /** What a canary built from git runs. */
  ref?: string
  commit_sha?: string
  build?: CanaryBuild
  /** Default branch to build from; missing when the app cannot be built. */
  git_ref?: string
  services?: CanaryService[] | null
}

export interface CanaryStartBody {
  image?: string
  ref?: string
  weight?: number
  stages?: number[]
  interval?: string
  max_error_rate?: number
  max_p95_ratio?: number
}

const LIVE_REFRESH_MS = 5000

export const canaryKeys = {
  detail: (appName: string) => [...appKeys.detail(appName), 'canary'] as const,
}

async function request(
  appName: string,
  method: string,
  suffix: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<Canary> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/canary${suffix}`,
    {
      method,
      headers: body ? { 'Content-Type': 'application/json' } : undefined,
      body: body ? JSON.stringify(body) : undefined,
      signal: methodSignal(method, signal),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `canary request failed: ${res.status}`),
    )
  }
  return (await res.json()) as Canary
}

export function canaryQueryOptions(appName: string) {
  return queryOptions({
    queryKey: canaryKeys.detail(appName),
    queryFn: ({ signal }) => request(appName, 'GET', '', undefined, signal),
    refetchInterval: (query) =>
      query.state.data?.staged ||
      query.state.data?.build ||
      query.state.data?.services?.length
        ? LIVE_REFRESH_MS
        : false,
  })
}

/** The service to show first: the app's own, else one that can take a canary when the app only holds the repository. */
export function defaultCanaryService(
  services: CanaryService[],
  appName: string,
): string {
  if (services.some((s) => s.name === appName)) return appName
  return services.find((s) => !s.reason)?.name ?? appName
}

export function useCanary(appName: string) {
  return useSuspenseQuery(canaryQueryOptions(appName))
}

export function useCanaryActions(appName: string) {
  const queryClient = useQueryClient()
  const onSuccess = (result: Canary) => {
    queryClient.setQueryData(canaryKeys.detail(appName), result)
    void queryClient.invalidateQueries({
      queryKey: appKeys.detail(appName),
      exact: true,
    })
    // Each service's answer also lists its siblings, so theirs is stale now.
    for (const { name } of result.services ?? []) {
      if (name === appName) continue
      void queryClient.invalidateQueries({ queryKey: canaryKeys.detail(name) })
    }
  }
  const start = useMutation<Canary, ApiError, CanaryStartBody>({
    mutationFn: (body) => request(appName, 'POST', '', body),
    onSuccess,
  })
  const setWeight = useMutation<Canary, ApiError, number>({
    mutationFn: (weight) => request(appName, 'PUT', '', { weight }),
    onSuccess,
  })
  const promote = useMutation<Canary, ApiError, void>({
    mutationFn: () => request(appName, 'POST', '/promote'),
    onSuccess,
  })
  const abort = useMutation<Canary, ApiError, void>({
    mutationFn: () => request(appName, 'DELETE', ''),
    onSuccess,
  })
  return { start, setWeight, promote, abort }
}
