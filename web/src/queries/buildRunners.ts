// Build runners: GET /api/v1/builds/runners, the per-app preference routes
// /api/v1/apps/{name}/build-runner and the build row (internal/api/build_runners.go).

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import type { BuildImageBloat } from './buildCenter'
import { pollMs, topicPollMs } from '../lib/pollTier'
import { apiRequest } from '@/lib/apiRequest'

export type RunnerKind = 'control_plane' | 'node'
export type RunnerStatus =
  'ready' | 'busy' | 'pressure' | 'draining' | 'offline'

export type RunnerMode = 'auto' | 'control_plane' | 'node'

export interface BuildRunner {
  id: string
  name: string
  kind: RunnerKind
  status: RunnerStatus
  health: string
  slots_used: number
  slots_total: number
  active_builds?: number
  waiting: number
  load: number
  pressure: string
  architecture?: string
  cpu_cores?: number
  labels: string[] | null
  last_seen_at?: string
  last_build_at?: string
  last_build_app?: string
  last_build_status?: string
  cache_bytes?: number
  trust?: string
  skip_reason?: string
  elastic?: boolean
  drivers?: string[]
  driver_capabilities?: RunnerDriver[]
  driver_skip?: string
  picked?: boolean
}

export interface DriverCapabilities {
  stage_events: boolean
  per_stage_cache: boolean
  cancel: boolean
  rootless: boolean
  needs_daemon: boolean
  platforms: string[] | null
}

export interface RunnerDriver {
  name: string
  capabilities: DriverCapabilities
}

export interface BuildRunnersView {
  strategy: string
  driver?: string
  pick_reason?: string
  runners: BuildRunner[] | null
}

export interface AppBuildRunner {
  app?: string
  mode?: RunnerMode
  node_id: string
  pinned: boolean
  labels: string[] | null
}

export interface AppBuildRunnerInput {
  mode: RunnerMode
  node_id: string
  pinned: boolean
  labels: string[]
}

// The build row fields the run view header reads.
export interface BuildRunnerInfo {
  runner_name?: string
  runner_reason?: string
  queue_wait_ms?: number
  image_bloat?: BuildImageBloat
}

export const buildRunnerKeys = {
  all: ['build-runners'] as const,
  app: (name: string) => ['build-runners', 'app', name] as const,
  row: (id: string) => ['build-runners', 'row', id] as const,
}

export function buildRunnersOptions() {
  return queryOptions({
    queryKey: buildRunnerKeys.all,
    queryFn: async ({ signal }) =>
      apiRequest<BuildRunnersView>('/api/v1/builds/runners', {
        signal,
        fallbackMessage: 'fetch build runners failed',
      }),
    retry: false,
    refetchInterval: pollMs('active'),
  })
}

export function useBuildRunners() {
  return useQuery(buildRunnersOptions())
}

function prefUrl(app: string): string {
  return `/api/v1/apps/${encodeURIComponent(app)}/build-runner`
}

export function useAppBuildRunner(app: string) {
  return useQuery({
    queryKey: buildRunnerKeys.app(app),
    queryFn: async ({ signal }) =>
      apiRequest<AppBuildRunner>(prefUrl(app), {
        signal,
        fallbackMessage: 'fetch build runner preference failed',
      }),
    retry: false,
  })
}

export function useSaveAppBuildRunner(app: string) {
  const queryClient = useQueryClient()
  return useMutation<AppBuildRunner, ApiError, AppBuildRunnerInput>({
    mutationFn: async (input) =>
      apiRequest<AppBuildRunner>(prefUrl(app), {
        method: 'PUT',
        body: input,
        fallbackMessage: 'save build runner preference failed',
      }),
    onSuccess: (view) => {
      queryClient.setQueryData(buildRunnerKeys.app(app), view)
    },
  })
}

export function useClearAppBuildRunner(app: string) {
  const queryClient = useQueryClient()
  return useMutation<AppBuildRunner, ApiError, void>({
    mutationFn: async () =>
      apiRequest<AppBuildRunner>(prefUrl(app), {
        method: 'DELETE',
        fallbackMessage: 'clear build runner preference failed',
      }),
    onSuccess: (view) => {
      queryClient.setQueryData(buildRunnerKeys.app(app), view)
    },
  })
}

// Image-only deploys have no build row; a 404 is "nothing to show", not an error.
export function useBuildRunnerInfo(deployId: string, polling: boolean) {
  return useQuery({
    queryKey: buildRunnerKeys.row(deployId),
    queryFn: async ({ signal }): Promise<BuildRunnerInfo | null> => {
      try {
        return await apiRequest<BuildRunnerInfo>(
          `/api/v1/builds/${encodeURIComponent(deployId)}`,
          { signal, fallbackMessage: 'fetch build failed' },
        )
      } catch (err) {
        if (err instanceof ApiError && err.status === 404) return null
        throw err
      }
    },
    retry: false,
    refetchInterval: polling ? pollMs('active') : false,
  })
}

export interface BuildFarmBucket {
  start: string
  builds: number
  avg_slots: number
  wait_p95_seconds: number
}

// GET /api/v1/builds/farm: fleet aggregate used to size the build farm.
export interface BuildFarmSummary {
  hours: number
  slots_total: number
  builds: number
  builds_per_hour: number
  wait_p50_seconds: number
  wait_p95_seconds: number
  cache_hit_ratio: number
  cache_known: boolean
  peak_slots: number
  buckets: BuildFarmBucket[] | null
}

export function useBuildFarmSummary() {
  return useQuery({
    queryKey: ['build-runners', 'farm'] as const,
    queryFn: async ({ signal }) =>
      apiRequest<BuildFarmSummary>('/api/v1/builds/farm', {
        signal,
        fallbackMessage: 'fetch build farm summary failed',
      }),
    retry: false,
    refetchInterval: () => topicPollMs('idle', 'builds'),
  })
}

export type PlacementKind = 'control_plane' | 'cloud' | 'mac' | 'linux'
export type PlacementStatus = 'online' | 'offline' | 'sleeping'
export type ControlPlanePolicy = 'last_resort' | 'never' | 'allow'

export interface PlacementNode {
  id: string
  name: string
  kind: PlacementKind
  status: PlacementStatus
  arch?: string
  slots_used: number
  slots_total: number
  position: number
  listed: boolean
  default: boolean
}

// GET and PUT /api/v1/builds/placement (root only, internal/api/build_placement.go).
export interface BuildPlacement {
  order: string[] | null
  default_node: string
  control_plane_policy: ControlPlanePolicy
  nodes: PlacementNode[] | null
}

export interface BuildPlacementInput {
  order: string[]
  default_node: string
  control_plane_policy: ControlPlanePolicy
}

const placementKey = ['build-runners', 'placement'] as const

// enabled stays false for non-root accounts so they never trigger the root-only 403.
export function useBuildPlacement(enabled: boolean) {
  return useQuery({
    queryKey: placementKey,
    enabled,
    queryFn: async ({ signal }) =>
      apiRequest<BuildPlacement>('/api/v1/builds/placement', {
        signal,
        fallbackMessage: 'fetch build placement failed',
      }),
    retry: false,
    refetchInterval: pollMs('active'),
  })
}

export function useSaveBuildPlacement() {
  const queryClient = useQueryClient()
  return useMutation<BuildPlacement, ApiError, BuildPlacementInput>({
    mutationFn: async (input) =>
      apiRequest<BuildPlacement>('/api/v1/builds/placement', {
        method: 'PUT',
        body: input,
        fallbackMessage: 'save build placement failed',
      }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: placementKey }),
  })
}

export interface ElasticPreview {
  enabled: boolean
  provisions:
    | {
        arch: string
        size: string
        region: string
        apps: string[] | null
        monthly_usd: number
      }[]
    | null
  destroys:
    | {
        runner_id: string
        arch: string
        idle_seconds: number
        reason: string
      }[]
    | null
  refusals: { arch: string; code: string; reason: string }[] | null
}

// GET /api/v1/builds/runners/elastic/preview (root only) plans and never acts.
export function useElasticPreview(enabled: boolean) {
  return useQuery({
    queryKey: ['build-runners', 'elastic-preview'] as const,
    enabled,
    queryFn: async ({ signal }) =>
      apiRequest<ElasticPreview>('/api/v1/builds/runners/elastic/preview', {
        signal,
        fallbackMessage: 'fetch elastic preview failed',
      }),
    retry: false,
  })
}
