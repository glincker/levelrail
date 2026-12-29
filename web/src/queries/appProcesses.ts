import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface AppProcess {
  name: string
  command?: string[]
  replicas: number
  /** Live container count, absent when the node cannot be read. */
  running?: number
}

export type ReleaseStatus =
  'pending' | 'running' | 'succeeded' | 'failed' | 'skipped'

export interface AppProcesses {
  processes: AppProcess[]
  release?: { command: string[]; status: ReleaseStatus; output?: string }
}

const RELEASE_POLL_MS = 3000
const WORKER_POLL_MS = 10_000

export const appProcessKeys = {
  list: (app: string) => ['appProcesses', app] as const,
}

const base = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/processes`

async function ensureOk(res: Response, fallback: string): Promise<Response> {
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res, fallback))
  }
  return res
}

export function useAppProcesses(app: string) {
  return useQuery({
    queryKey: appProcessKeys.list(app),
    queryFn: async ({ signal }): Promise<AppProcesses> => {
      const res = await ensureOk(
        await fetch(base(app), { signal: readSignal(signal) }),
        'load processes failed',
      )
      return (await res.json()) as AppProcesses
    },
    // A release moves on its own, so follow it until it settles.
    refetchInterval: (q) => {
      const status = q.state.data?.release?.status
      if (status === 'pending' || status === 'running') return RELEASE_POLL_MS
      const converging = q.state.data?.processes.some(
        (p) => p.running !== undefined && p.running !== p.replicas,
      )
      return converging ? WORKER_POLL_MS : false
    },
  })
}

// A refused change (a conflict) also refetches, so the card never shows a stale count.
export function useScaleProcess(app: string) {
  const qc = useQueryClient()
  const queryKey = appProcessKeys.list(app)
  return useApiMutation({
    fn: async (input: { process: string; replicas: number }) => {
      await ensureOk(
        await fetch(`${base(app)}/${encodeURIComponent(input.process)}`, {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ replicas: input.replicas }),
        }),
        'scale process failed',
      )
    },
    invalidate: [queryKey],
    onError: () => void qc.invalidateQueries({ queryKey }),
  })
}

export function useRetryRelease(app: string) {
  const qc = useQueryClient()
  const queryKey = appProcessKeys.list(app)
  return useApiMutation({
    fn: async () => {
      await ensureOk(
        await fetch(`${base(app)}/release/retry`, { method: 'POST' }),
        'retry release failed',
      )
    },
    invalidate: [queryKey],
    onError: () => void qc.invalidateQueries({ queryKey }),
  })
}

// ref: 0c7df4af2780
