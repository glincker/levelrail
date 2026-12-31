import { useEffect } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

const POLL_2000_MS = 2000

export type UpstreamState =
  | 'available'
  | 'moved'
  | 'gone'
  | 'not_allowed'
  | 'rate_limited'
  | 'not_checked'

export interface UpstreamImage {
  app: string
  image: string
  source: string
  state: UpstreamState
  checked_at?: string
  kept_id?: string
}

export interface UpstreamReport {
  images: UpstreamImage[] | null
  total: number
  gone: number
  gone_without_copy: number
  skipped: number
}

export interface KeepRequest {
  apps?: string[]
  all?: boolean
  registry_id?: string
  dry_run?: boolean
  plan_hash?: string
}

export interface KeepItem {
  app: string
  image?: string
  size_bytes?: number
  size_known: boolean
  status:
    | 'ready'
    | 'already_kept'
    | 'copying'
    | 'kept'
    | 'blocked'
    | 'failed'
    | 'not_found'
  reason?: string
}

export interface KeepPlan {
  state?: 'running' | 'done'
  plan_hash: string
  registry: string
  items: KeepItem[] | null
  total_bytes: number
  kept: number
  failed: number
}

export interface KeptImage {
  id: string
  source: string
  copy_ref: string
  size_bytes: number
  used_by: string[] | null
  used_by_others: boolean
}

export interface KeptRemoval {
  plan_hash: string
  image: KeptImage
  blocked: boolean
  removed: boolean
  copy_remains: boolean
}

export const imageKeepKeys = {
  upstream: () => ['image-upstream'] as const,
  kept: () => ['image-kept'] as const,
  job: () => ['image-keep-job'] as const,
}

async function call<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as T
}

function post<T>(path: string, body: unknown): Promise<T> {
  return call<T>(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function useUpstreamImages() {
  return useQuery({
    queryKey: imageKeepKeys.upstream(),
    retry: false,
    queryFn: ({ signal }) =>
      call<UpstreamReport>('/api/v1/images/upstream', { signal }),
  })
}

export function useKeptImages() {
  return useQuery({
    queryKey: imageKeepKeys.kept(),
    retry: false,
    queryFn: async ({ signal }) => {
      const body = await call<{ images: KeptImage[] | null }>(
        '/api/v1/images/keep',
        { signal },
      )
      return body.images ?? []
    },
  })
}

export function useCheckUpstream() {
  return useApiMutation<UpstreamReport>({
    meta: { errorToast: false },
    invalidate: [imageKeepKeys.upstream()],
    fn: () => post<UpstreamReport>('/api/v1/images/upstream/check', {}),
  })
}

export function useKeepPlan() {
  return useApiMutation<KeepPlan, KeepRequest>({
    meta: { errorToast: false },
    invalidate: [],
    fn: (req) =>
      post<KeepPlan>('/api/v1/images/keep', { ...req, dry_run: true }),
  })
}

/** Starts the copies; useKeepJob follows them. */
export function useKeepImages() {
  return useApiMutation<KeepPlan, KeepRequest>({
    meta: { errorToast: false },
    invalidate: [],
    fn: (req) => post<KeepPlan>('/api/v1/images/keep', req),
  })
}

export function useKeepJob(started: boolean) {
  const queryClient = useQueryClient()
  const job = useQuery<KeepPlan>({
    queryKey: imageKeepKeys.job(),
    enabled: started,
    retry: false,
    gcTime: 0,
    refetchInterval: (q) =>
      q.state.data?.state === 'running' ? POLL_2000_MS : false,
    queryFn: ({ signal }) =>
      call<KeepPlan>('/api/v1/images/keep/job', { signal }),
  })
  const done = started && job.data?.state === 'done'
  useEffect(() => {
    if (!done) return
    void queryClient.invalidateQueries({ queryKey: imageKeepKeys.upstream() })
    void queryClient.invalidateQueries({ queryKey: imageKeepKeys.kept() })
  }, [done, queryClient])
  return job
}

export function useRemovalPlan(id: string) {
  return useQuery({
    queryKey: [...imageKeepKeys.kept(), 'removal', id],
    retry: false,
    gcTime: 0,
    queryFn: ({ signal }) =>
      call<KeptRemoval>(
        `/api/v1/images/keep/${encodeURIComponent(id)}?dry_run=true`,
        { method: 'DELETE', signal },
      ),
  })
}

export function useRemoveKeptImage() {
  return useApiMutation<KeptRemoval, { id: string; planHash: string }>({
    meta: { errorToast: false },
    invalidate: [imageKeepKeys.upstream(), imageKeepKeys.kept()],
    fn: ({ id, planHash }) =>
      call<KeptRemoval>(
        `/api/v1/images/keep/${encodeURIComponent(id)}?plan_hash=${encodeURIComponent(planHash)}`,
        { method: 'DELETE' },
      ),
  })
}

// ref: 192da13c330d
