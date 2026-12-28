// Hub: GET /api/v1/hub, deploys, pipeline runs and build nodes in one cursor-paged read.

import { infiniteQueryOptions, useInfiniteQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pollMs } from '../lib/pollTier'
import { readSignal } from '../lib/apiRequest'

export type HubKind = 'deploy' | 'pipeline'
export type HubCacheState = 'hit' | 'partial' | 'miss' | 'unknown'

export interface HubStage {
  key: string
  name: string
  status: string
  duration_ms: number
  cache: { state: HubCacheState }
  node?: { id: string; why?: string }
}

export interface HubRun {
  kind: HubKind
  id: string
  app: string
  name?: string
  status: string
  reason?: string
  started_at?: string
  duration_ms: number
  stages: HubStage[] | null
}

export interface HubNode {
  id: string
  name: string
  kind: string
  status: string
  slots_used: number
  slots_total: number
  waiting: number
  pressure: string
  drivers?: string[] | null
  elastic?: boolean
  picked?: boolean
}

export interface HubPage {
  runs: HubRun[] | null
  nodes: HubNode[] | null
  limit: number
  next_cursor?: string
}

export interface HubFilters {
  app: string
  status: string
  kind: string
}

export const EMPTY_HUB_FILTERS: HubFilters = { app: '', status: '', kind: '' }

export const hubKeys = {
  all: ['hub'] as const,
  list: (f: HubFilters) => [...hubKeys.all, f] as const,
}

export function hubUrl(f: HubFilters, cursor: string): string {
  const q = new URLSearchParams()
  if (f.app) q.set('app', f.app)
  if (f.status) q.set('status', f.status)
  if (f.kind) q.set('kind', f.kind)
  if (cursor) q.set('cursor', cursor)
  const qs = q.toString()
  return qs ? `/api/v1/hub?${qs}` : '/api/v1/hub'
}

async function fetchHub(
  f: HubFilters,
  cursor: string,
  signal?: AbortSignal,
): Promise<HubPage> {
  const res = await fetch(hubUrl(f, cursor), { signal: readSignal(signal) })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `hub failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as HubPage
}

export function hubQueryOptions(f: HubFilters) {
  return infiniteQueryOptions({
    queryKey: hubKeys.list(f),
    queryFn: ({ signal, pageParam }) => fetchHub(f, pageParam, signal),
    initialPageParam: '',
    getNextPageParam: (last) => last.next_cursor || undefined,
    refetchInterval: pollMs('active'),
  })
}

export function useHub(f: HubFilters) {
  return useInfiniteQuery(hubQueryOptions(f))
}
