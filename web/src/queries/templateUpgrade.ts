// Template upgrade contract: GET and POST /apps/{name}/template-upgrade and
// GET /apps/{name}/template-upgrade/run. The plan resolves to null on any
// non-2xx because most apps are not template apps.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest, readSignal } from '../lib/apiRequest'
import { updateCenterKey } from './updateCenter'

export type UpgradeRisk = 'none' | 'low' | 'medium' | 'high'

export interface UpgradeBlocker {
  code: string
  service: string
  detail: string
}

export interface UpgradeServicePlan {
  name: string
  status: string
  image?: { from?: string; to?: string; kind: string; preserved?: boolean }
  env?: ReadonlyArray<{ name: string; action: string }>
  volumes?: ReadonlyArray<{ name: string; action: string }>
  ports?: ReadonlyArray<{ port: number; action: string }>
}

export interface TemplateUpgradePlan {
  app_id: string
  template_id: string
  risk: UpgradeRisk
  has_changes: boolean
  automatic: boolean
  blockers: ReadonlyArray<UpgradeBlocker>
  services: ReadonlyArray<UpgradeServicePlan>
  recheck_seconds: number
  added_capabilities?: ReadonlyArray<string>
  // Protected stack members; an upgrade that changes one is refused.
  locked_services?: ReadonlyArray<string>
}

export type UpgradeRunState =
  | 'watching'
  | 'succeeded'
  | 'rolled_back'
  | 'rollback_failed'
  | 'refused'
  | 'interrupted'

export interface TemplateUpgradeRun {
  app_id: string
  state: UpgradeRunState
  message?: string
  from_revision: number
  to_revision: number
  rollback_revision?: number
  started_at?: string
  finished_at?: string
}

export interface TemplateUpgradeFleetItem {
  app_id: string
  template_id: string
  from_version: string
  to_version: string
  risk: UpgradeRisk
  automatic: boolean
  bulk_eligible: boolean
}

export interface TemplateUpgradeFleet {
  apps: ReadonlyArray<TemplateUpgradeFleetItem>
  recent_runs: ReadonlyArray<TemplateUpgradeRun>
  bulk_max_apps: number
}

export interface BulkUpgradeResult {
  app_id: string
  status: 'planned' | 'started' | 'skipped' | 'refused'
  message?: string
}

export interface BulkUpgradeResponse {
  dry_run: boolean
  confirm_token?: string
  results: ReadonlyArray<BulkUpgradeResult>
}

const RUN_POLL_MS = 3_000
const DEFAULT_RECHECK_MS = 3_600_000
const FLEET_POLL_MS = 60_000
const FLEET_URL = '/api/v1/template-upgrades'

export const templateUpgradeKeys = {
  fleet: ['template-upgrades'] as const,
  plan: (app: string) => ['apps', app, 'template-upgrade'] as const,
  run: (app: string) => ['apps', app, 'template-upgrade', 'run'] as const,
}

function base(app: string): string {
  return `/api/v1/apps/${encodeURIComponent(app)}/template-upgrade`
}

async function fetchPlan(
  app: string,
  signal?: AbortSignal,
): Promise<TemplateUpgradePlan | null> {
  const res = await fetch(base(app), { signal: readSignal(signal) })
  if (!res.ok) return null
  return (await res.json()) as TemplateUpgradePlan
}

async function fetchRun(
  app: string,
  signal?: AbortSignal,
): Promise<TemplateUpgradeRun | null> {
  const res = await fetch(`${base(app)}/run`, { signal: readSignal(signal) })
  if (!res.ok) return null
  return (await res.json()) as TemplateUpgradeRun
}

export function templateUpgradePlanQueryOptions(app: string) {
  return queryOptions({
    queryKey: templateUpgradeKeys.plan(app),
    queryFn: ({ signal }) => fetchPlan(app, signal),
    retry: false,
    staleTime: 60_000,
  })
}

export function useTemplateUpgradePlan(app: string) {
  return useQuery({
    ...templateUpgradePlanQueryOptions(app),
    refetchInterval: (query) =>
      (query.state.data?.recheck_seconds ?? 0) * 1000 || DEFAULT_RECHECK_MS,
  })
}

export function useTemplateUpgradeRun(app: string, enabled: boolean) {
  return useQuery({
    queryKey: templateUpgradeKeys.run(app),
    queryFn: ({ signal }) => fetchRun(app, signal),
    enabled,
    retry: false,
    refetchInterval: (query) =>
      query.state.data?.state === 'watching' ? RUN_POLL_MS : false,
  })
}

export function useApplyTemplateUpgrade(app: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: async ({
      acceptRisk,
      acceptCapabilities,
      restoreData = false,
    }: {
      acceptRisk: boolean
      acceptCapabilities: ReadonlyArray<string>
      restoreData?: boolean
    }): Promise<TemplateUpgradeRun> => {
      return apiRequest<TemplateUpgradeRun>(base(app), {
        method: 'POST',
        body: {
          accept_risk: acceptRisk,
          accept_capabilities: acceptCapabilities,
          ...(restoreData ? { restore_data: true } : {}),
        },
        fallbackMessage: 'template upgrade failed',
      })
    },
    onSuccess: (run) => {
      queryClient.setQueryData(templateUpgradeKeys.run(app), run)
    },
    onSettled: () => {
      void queryClient.invalidateQueries({
        queryKey: templateUpgradeKeys.plan(app),
      })
      void queryClient.invalidateQueries({
        queryKey: templateUpgradeKeys.fleet,
      })
      void queryClient.invalidateQueries({ queryKey: updateCenterKey })
    },
  })
}

// A caller without access to the fleet (403) gets null, so the card stays hidden.
async function fetchFleet(
  signal?: AbortSignal,
): Promise<TemplateUpgradeFleet | null> {
  const res = await fetch(FLEET_URL, { signal: readSignal(signal) })
  if (res.status === 403) return null
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `template upgrades failed: ${res.status}`),
    )
  }
  return (await res.json()) as TemplateUpgradeFleet
}

export function useTemplateUpgradeFleet() {
  return useQuery({
    queryKey: templateUpgradeKeys.fleet,
    queryFn: ({ signal }) => fetchFleet(signal),
    retry: false,
    refetchInterval: (query) =>
      query.state.data?.recent_runs.some((r) => r.state === 'watching')
        ? RUN_POLL_MS
        : FLEET_POLL_MS,
  })
}

export function useBulkTemplateUpgrade() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: async ({
      apps,
      confirmToken,
    }: {
      apps: ReadonlyArray<string>
      /** Omitted means a dry run: nothing starts. */
      confirmToken?: string
    }): Promise<BulkUpgradeResponse> => {
      const res = await fetch(`${FLEET_URL}/bulk`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          apps,
          dry_run: confirmToken === undefined,
          confirm_token: confirmToken,
        }),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `bulk upgrade failed: ${res.status}`),
        )
      }
      return (await res.json()) as BulkUpgradeResponse
    },
    onSuccess: (resp) => {
      if (resp.dry_run) return
      void queryClient.invalidateQueries({
        queryKey: templateUpgradeKeys.fleet,
      })
    },
  })
}
