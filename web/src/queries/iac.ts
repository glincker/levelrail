// Fetchers and hooks for the declarative resource endpoints
// (internal/api/iac.go): POST /api/v1/apply/plan, POST /api/v1/apply and
// GET /api/v1/export.

import {
  queryOptions,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { appKeys } from './apps'
import { projectKeys } from './projects'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

export type IacAction = 'create' | 'update' | 'delete' | 'noop' | 'error'
export type IacFieldOp = 'add' | 'change' | 'remove' | 'keep'

export interface IacFieldChange {
  path: string
  op: IacFieldOp
  old?: string
  new?: string
}

export interface IacChange {
  kind: string
  name: string
  scope?: string
  action: IacAction
  fields?: IacFieldChange[]
  kept?: IacFieldChange[]
  warnings?: string[]
  reason?: string
  code?: string
  denied?: boolean
  file?: string
  line?: number
}

export interface IacSummary {
  create: number
  update: number
  delete: number
  noop: number
  error: number
}

export interface IacProviderDelta {
  key: string
  label: string
  before_usd: number
  after_usd: number
  delta_usd: number
}

// Advice beside a plan (internal/iac/footprint.go); never hashed or enforced.
export interface IacPlanEstimate {
  unsized?: string[]
  cost?: IacProviderDelta[] | null
  capacity: {
    verdict: string
    message: string
    added_cpu_milli: number
    added_memory_bytes: number
    nodes?: string[]
  }
}

export interface IacPlan {
  estimate?: IacPlanEstimate
  source?: string
  prune?: boolean
  changes: IacChange[]
  summary: IacSummary
  hash: string
}

export interface IacIssue {
  file?: string
  path?: string
  line: number
  message: string
  code?: string
}

export type IacItemStatus = 'applied' | 'failed' | 'denied' | 'skipped' | 'noop'

export interface IacItemResult extends IacChange {
  status: IacItemStatus
  error?: string
}

export interface IacApplyResult {
  plan: IacPlan
  results: IacItemResult[]
  applied: number
  failed: number
  skipped: number
}

export interface IacFile {
  name: string
  content: string
}

export interface IacRequest {
  files: IacFile[]
  source?: string
  project?: string
  prune?: boolean
  no_deploy?: boolean
  continue_on_error?: boolean
  expected_plan_hash?: string
}

export interface IacExportFile {
  name: string
  kind: string
  content: string
}

export interface IacExportResult {
  files: IacExportFile[]
  warnings?: string[]
}

// Thrown for a 422: the files did not validate, with file and line per issue.
export class IacIssuesError extends ApiError {
  readonly issues: IacIssue[]

  constructor(issues: IacIssue[]) {
    super(422, 'The resource files are invalid.')
    this.name = 'IacIssuesError'
    this.issues = issues
  }
}

async function iacRequest<T>(
  url: string,
  init: RequestInit | undefined,
  what: string,
): Promise<T> {
  const res = await fetch(url, init)
  if (res.status === 422) {
    const body = (await res.json().catch(() => null)) as {
      issues?: IacIssue[]
    } | null
    if (body?.issues?.length) throw new IacIssuesError(body.issues)
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

function postJson(body: IacRequest): RequestInit {
  return {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  }
}

export function usePlanIac() {
  return useMutation<IacPlan, ApiError, IacRequest>({
    mutationFn: async (req) => {
      const out = await iacRequest<{
        plan: IacPlan
        estimate?: IacPlanEstimate
      }>('/api/v1/apply/plan', postJson(req), 'plan')
      return out.estimate ? { ...out.plan, estimate: out.estimate } : out.plan
    },
  })
}

// x-stability per kind from the published schema; a kind that is absent is stable.
export function iacSchemaQueryOptions() {
  return queryOptions({
    queryKey: ['iac-schema'] as const,
    staleTime: Infinity,
    queryFn: async ({ signal }): Promise<Record<string, string>> => {
      const body = await iacRequest<{ 'x-stability'?: Record<string, string> }>(
        '/api/v1/apply/schema',
        { signal: readSignal(signal) },
        'schema',
      )
      return body['x-stability'] ?? {}
    },
  })
}

export function useApplyIac() {
  const queryClient = useQueryClient()
  return useMutation<IacApplyResult, ApiError, IacRequest>({
    mutationFn: async (req) => {
      const out = await iacRequest<{ result: IacApplyResult }>(
        '/api/v1/apply',
        postJson(req),
        'apply',
      )
      return out.result
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: appKeys.all })
      void queryClient.invalidateQueries({ queryKey: projectKeys.all })
    },
  })
}

export interface IacExportParams {
  project?: string
  app?: string
  database?: string
  node?: string
  includeEnvValues: boolean
}

export function useExportIac() {
  return useMutation<IacExportResult, ApiError, IacExportParams>({
    mutationFn: (params) => {
      const q = new URLSearchParams()
      if (params.project) q.set('project', params.project)
      if (params.app) q.set('app', params.app)
      if (params.database) q.set('database', params.database)
      if (params.node) q.set('node', params.node)
      q.set('include_env_values', String(params.includeEnvValues))
      return iacRequest<IacExportResult>(
        `/api/v1/export?${q.toString()}`,
        undefined,
        'export',
      )
    },
  })
}
