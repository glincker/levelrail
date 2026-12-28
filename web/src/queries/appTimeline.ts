// Activity timeline and pending-changes contract (GET /apps/{name}/timeline,
// GET /apps/{name}/pending-changes, POST /apps/{name}/apply-pending). Both
// reads resolve to null on 404 or 501 so the page works before the backend
// lands.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { appKeys } from './apps'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { topicPollMs } from '@/lib/pollTier'
import { readSignal } from '../lib/apiRequest'

export type TimelineKind =
  | 'deploy'
  | 'restart'
  | 'env_change'
  | 'secret_change'
  | 'config_change'
  | 'rollback'
  | 'scale'
  | 'freeze_override'
  | 'scan_gate_override'
  | 'suspend'
  | 'resume'
  | 'slept'
  | 'woke'
  | 'wake_failed'
  | 'self_heal'
  | 'container_stop'
  | 'worker_stop'

export type TimelineStatus =
  'succeeded' | 'failed' | 'in_progress' | 'pending' | 'info'

export interface TimelineEntry {
  id: string
  at: string
  kind: TimelineKind
  status: TimelineStatus
  actor: string
  title: string
  detail?: string
  ref?: { type: 'deploy_attempt'; id: string }
}

export interface PendingChange {
  kind: 'env' | 'secret' | 'config' | 'shared'
  keys?: string[]
  since: string
}

/** Set where saved changes need an approved deploy and the settings of the last release are kept. */
export interface ReleasedStatus {
  released_at: string
  stopped: boolean
  readable: boolean
  waiting: number
  changes: PendingChange[]
  can_release: boolean
  /** Names exactly the listed changes for a releasing start; only for a caller who may release. */
  plan?: string
  message: string
}

export interface PendingChanges {
  pending: boolean
  changes: PendingChange[]
  apply_action: 'restart' | 'redeploy'
  released?: ReleasedStatus
}

const TIMELINE_LIMIT = 8
// Deploy writes nudge these over the change stream, so the poll is the fallback.
const timelinePollMs = () => topicPollMs('active', 'deploys')

export const timelineKeys = {
  list: (appName: string) => [...appKeys.detail(appName), 'timeline'] as const,
  pending: (appName: string) =>
    [...appKeys.detail(appName), 'pending-changes'] as const,
}

function isMissing(status: number): boolean {
  return status === 404 || status === 501
}

export async function fetchTimeline(
  appName: string,
  signal?: AbortSignal,
): Promise<TimelineEntry[] | null> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/timeline?limit=${TIMELINE_LIMIT}`,
    { signal: readSignal(signal) },
  )
  if (isMissing(res.status)) return null
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch timeline failed: ${res.status}`),
    )
  }
  const body = (await res.json()) as { items?: TimelineEntry[] | null }
  return body.items ?? []
}

export async function fetchPendingChanges(
  appName: string,
  signal?: AbortSignal,
): Promise<PendingChanges | null> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/pending-changes`,
    { signal: readSignal(signal) },
  )
  if (isMissing(res.status)) return null
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch pending changes failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as PendingChanges
}

/** Resolves to null when the backend has no timeline endpoint yet. */
export function useAppTimeline(appName: string, enabled = true) {
  return useQuery({
    enabled: enabled && appName !== '',
    queryKey: timelineKeys.list(appName),
    queryFn: ({ signal }) => fetchTimeline(appName, signal),
    refetchInterval: timelinePollMs,
    retry: false,
  })
}

export function pendingChangesQueryOptions(appName: string) {
  return queryOptions({
    queryKey: timelineKeys.pending(appName),
    queryFn: ({ signal }) => fetchPendingChanges(appName, signal),
    retry: false,
  })
}

export function usePendingChanges(appName: string) {
  return useQuery({
    ...pendingChangesQueryOptions(appName),
    refetchInterval: timelinePollMs,
  })
}

export async function applyPending(appName: string): Promise<void> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/apply-pending`,
    { method: 'POST' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `apply pending changes failed: ${res.status}`,
      ),
    )
  }
}

export function useApplyPending(appName: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: () => applyPending(appName),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: appKeys.detail(appName) })
    },
  })
}
