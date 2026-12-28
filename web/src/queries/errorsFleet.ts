// /api/v1/observability/errors (internal/api/errors_fleet.go).
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { ErrorIssue, ErrorStatus } from '../types/errorTracking'
import { pollMs } from '@/lib/pollTier'
import { readSignal } from '../lib/apiRequest'

const BASE = '/api/v1/observability/errors'

export type FleetErrorIssue = ErrorIssue & { app: string }

export interface FleetErrorList {
  issues: FleetErrorIssue[] | null
  truncated: boolean
}

export interface ErrorCause {
  id: string
  kind: 'shared_dependency' | 'deploy' | 'repository'
  subject_kind?: 'database' | 'app'
  subject?: string
  reason: string
  since_ns: number
  until_ns: number
  events: number
  apps: string[]
  issues: FleetErrorIssue[]
  rollback?: {
    app: string
    deploy_id: string
    previous_id: string
    previous_label: string
  }
}

export interface ErrorCauseList {
  causes: ErrorCause[] | null
  truncated: boolean
  incomplete: boolean
  max_change: number
}

export interface ErrorStatusItem {
  app: string
  fingerprint: string
  seen: ErrorStatus
  to?: ErrorStatus
}

export type ErrorMoveState =
  'would' | 'done' | 'unchanged' | 'changed' | 'gone' | 'denied' | 'failed'

export interface ErrorStatusResponse {
  dry_run: boolean
  results: {
    app: string
    fingerprint: string
    title?: string
    from?: ErrorStatus
    to: ErrorStatus
    state: ErrorMoveState
  }[]
  undo: ErrorStatusItem[] | null
  /** Set here when a later part failed; unsent items are marked failed. */
  error?: string
  unsent?: ErrorStatusItem[]
}

export interface FleetErrorFilters {
  status?: string
  sinceHours?: string
  only?: string
  q?: string
  app?: string
  project?: string
}

export const errorFleetKeys = {
  all: ['errorsFleet'] as const,
  list: (f: FleetErrorFilters) => [...errorFleetKeys.all, 'list', f] as const,
  causes: (f: FleetErrorFilters) =>
    [...errorFleetKeys.all, 'causes', f] as const,
}

function search(f: FleetErrorFilters): string {
  const q = new URLSearchParams()
  if (f.status) q.set('status', f.status)
  if (f.sinceHours) q.set('since', `${f.sinceHours}h`)
  if (f.only) q.set('only', f.only)
  if (f.q) q.set('q', f.q)
  if (f.app) q.set('app', f.app)
  if (f.project) q.set('project', f.project)
  const s = q.toString()
  return s ? `?${s}` : ''
}

async function json<T>(res: Response, what: string): Promise<T> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useFleetErrors(f: FleetErrorFilters) {
  return useQuery({
    queryKey: errorFleetKeys.list(f),
    refetchInterval: pollMs('active'),
    queryFn: async ({ signal }) =>
      json<FleetErrorList>(
        await fetch(`${BASE}${search(f)}`, { signal: readSignal(signal) }),
        'list errors',
      ),
  })
}

export function useErrorCauses(f: FleetErrorFilters) {
  return useQuery({
    queryKey: errorFleetKeys.causes(f),
    refetchInterval: pollMs('active'),
    queryFn: async ({ signal }) =>
      json<ErrorCauseList>(
        await fetch(`${BASE}/causes${search(f)}`, {
          signal: readSignal(signal),
        }),
        'list error causes',
      ),
  })
}

/** Sends a change larger than the server's limit in parts and merges the answers. */
export async function setFleetErrorStatusInChunks(
  items: ErrorStatusItem[],
  dryRun: boolean,
  size: number | undefined,
): Promise<ErrorStatusResponse> {
  const step = size && size > 0 ? size : Math.max(items.length, 1)
  const out: ErrorStatusResponse = { dry_run: dryRun, results: [], undo: [] }
  for (let at = 0; at < items.length; at += step) {
    let part: ErrorStatusResponse
    try {
      part = await setFleetErrorStatus(items.slice(at, at + step), dryRun)
    } catch (err) {
      out.error = err instanceof Error ? err.message : String(err)
      out.unsent = items.slice(at)
      out.results.push(
        ...out.unsent.map((i) => ({
          app: i.app,
          fingerprint: i.fingerprint,
          from: i.seen,
          to: i.to ?? i.seen,
          state: 'failed' as const,
        })),
      )
      break
    }
    out.results.push(...part.results)
    out.undo = [...(out.undo ?? []), ...(part.undo ?? [])]
  }
  return out
}

export async function setFleetErrorStatus(
  items: ErrorStatusItem[],
  dryRun: boolean,
) {
  const res = await fetch(`${BASE}/status`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ items, dry_run: dryRun }),
  })
  return json<ErrorStatusResponse>(res, 'update errors')
}

// ref: d9e2c190be0a
