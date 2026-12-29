import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { databaseKeys } from './databases'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

// Wire shapes of internal/api/database_branches_api.go.
export interface BranchResource {
  name: string
  parent: string
  root: string
  mode: string
  state: string
  state_reason?: string
  clone_path?: string
  clone_path_reason?: string
  protected: boolean
  expires_at?: string
  size_bytes: number
  created_at: string
}

export interface BranchList {
  root: string
  branches: BranchResource[]
}

export interface BranchCapability {
  modes: Record<string, { available: boolean; reason?: string }>
  branches: boolean
}

export interface CreateBranchInput {
  name: string
  mode: string
  parent?: string
  ttl: string
  protected: boolean
}

const base = (name: string) => `/api/v1/databases/${encodeURIComponent(name)}`
const branchKey = (name: string) =>
  [...databaseKeys.detail(name), 'branches'] as const
// Transitional states poll until the clone settles.
const SETTLED = new Set(['ready', 'failed', 'promoted'])
const POLL_MS = Number(import.meta.env.VITE_BRANCH_POLL_MS ?? 4000)

async function call<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `branches failed: ${res.status}`),
    )
  }
  return res.status === 204 ? (undefined as T) : ((await res.json()) as T)
}

export function useDatabaseBranches(name: string) {
  return useQuery({
    queryKey: branchKey(name),
    queryFn: ({ signal }) =>
      call<BranchList>(`${base(name)}/branches`, {
        signal: readSignal(signal),
      }),
    refetchInterval: (q) =>
      q.state.data?.branches.some((b) => !SETTLED.has(b.state))
        ? POLL_MS
        : false,
    retry: false,
  })
}

export function useBranchCapabilities(name: string) {
  return useQuery({
    queryKey: [...branchKey(name), 'capabilities'] as const,
    queryFn: ({ signal }) =>
      call<BranchCapability>(`${base(name)}/branch-capabilities`, {
        signal: readSignal(signal),
      }),
    staleTime: 5 * 60_000,
  })
}

function useBranchMutation<V>(name: string, fn: (v: V) => Promise<unknown>) {
  return useApiMutation<unknown, V>({ fn, invalidate: [branchKey(name)] })
}

const json = (method: string, body: unknown): RequestInit => ({
  method,
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify(body),
})

export function useCreateBranch(name: string) {
  return useBranchMutation(name, (v: CreateBranchInput) =>
    call(`${base(name)}/branches`, json('POST', v)),
  )
}

export function useProtectBranch(name: string) {
  return useBranchMutation(name, (v: { branch: string; protect: boolean }) =>
    call(
      `${base(name)}/branches/${encodeURIComponent(v.branch)}`,
      json('PATCH', { protected: v.protect }),
    ),
  )
}

export type BranchAction = 'reset' | 'promote' | 'delete'

export function useBranchAction(name: string) {
  return useBranchMutation(
    name,
    (v: { branch: string; action: BranchAction }) => {
      const url = `${base(name)}/branches/${encodeURIComponent(v.branch)}`
      return v.action === 'delete'
        ? call(url, json('DELETE', { confirm: v.branch }))
        : call(`${url}/${v.action}`, json('POST', { confirm: v.branch }))
    },
  )
}

export type BranchRefreshStatus =
  | 'running'
  | 'succeeded'
  | 'failed'
  | 'unknown'
  | 'skipped'
  | 'missed'
  | 'interrupted'

// Wire shapes of internal/api/database_branch_refresh.go.
export interface BranchRefreshRun {
  id: string
  started_by: 'schedule' | 'manual'
  status: BranchRefreshStatus
  reason?: string
  duration_ms: number
  started_at: string
}

export interface BranchRefresh {
  available: boolean
  reason?: string
  masked: boolean
  min_interval: string
  schedule?: {
    cron: string
    timezone: string
    enabled: boolean
    paused_reason?: string
    /** Columns of the parent without a masking rule that paused the schedule. */
    new_columns?: string[]
    next_run_at?: string
  }
  runs: BranchRefreshRun[]
}

export function useBranchRefresh(name: string, branch: string) {
  return useQuery({
    queryKey: [...branchKey(name), 'refresh', branch] as const,
    queryFn: ({ signal }) =>
      call<BranchRefresh>(
        `${base(name)}/branches/${encodeURIComponent(branch)}/refresh`,
        { signal: readSignal(signal) },
      ),
    refetchInterval: (q) =>
      q.state.data?.runs.some((r) => r.status === 'running') ? POLL_MS : false,
    retry: false,
  })
}

export type BranchRefreshInput =
  | { kind: 'set'; cron: string; timezone: string }
  | { kind: 'run' | 'pause' | 'remove' }

export function useBranchRefreshAction(name: string, branch: string) {
  return useBranchMutation(name, (v: BranchRefreshInput) => {
    const url = `${base(name)}/branches/${encodeURIComponent(branch)}/refresh`
    switch (v.kind) {
      case 'set':
        return call(
          url,
          json('PUT', {
            cron: v.cron,
            timezone: v.timezone,
            confirm: branch,
          }),
        )
      case 'run':
        return call(`${url}/run`, json('POST', { confirm: branch }))
      case 'pause':
        return call(url, json('PUT', { enabled: false }))
      case 'remove':
        return call(url, { method: 'DELETE' })
    }
  })
}

// Wire shape of GET .../branches/{branch}/schema-diff (internal/api/database_branches_schema_diff.go).
export interface SchemaDiffChange {
  object:
    | 'schema'
    | 'table'
    | 'column'
    | 'index'
    | 'constraint'
    | 'view'
    | 'sequence'
    | 'enum'
  kind: 'added' | 'removed' | 'changed'
  schema: string
  table?: string
  name: string
  before?: string
  after?: string
  // Set when the statement deletes stored data or may shorten it.
  data_loss?: boolean
}

export interface SchemaDiff {
  branch: string
  against: string
  summary: { added: number; removed: number; changed: number }
  changes: SchemaDiffChange[]
  sql: string
  truncated: boolean
}

// against is empty for the parent; a diff is a point in time read, so it never refetches by itself.
export function useBranchSchemaDiff(
  name: string,
  branch: string,
  against: string,
  enabled: boolean,
) {
  const q = against ? `?against=${encodeURIComponent(against)}` : ''
  return useQuery({
    queryKey: [...branchKey(name), 'schema-diff', branch, against] as const,
    queryFn: ({ signal }) =>
      call<SchemaDiff>(
        `${base(name)}/branches/${encodeURIComponent(branch)}/schema-diff${q}`,
        { signal: readSignal(signal) },
      ),
    enabled,
    retry: false,
    staleTime: 0,
    gcTime: 0,
  })
}
