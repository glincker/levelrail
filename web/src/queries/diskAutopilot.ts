// Disk autopilot (internal/api/disk_autopilot.go).
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { janitorKeys } from './janitor'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface DiskAutopilotClass {
  kind: string
  count: number
  bytes: number
  reason?: string
}

export interface DiskAutopilotResult {
  outcome: string
  reason?: string
  dry_run: boolean
  free_percent: number
  planned: DiskAutopilotClass[] | null
  reclaimed_bytes: number
}

export interface DiskAutopilotStatus {
  settings: { enabled: boolean; threshold_free_percent: number }
  last_run?: string
  last_reclaimed_bytes: number
  cooldown_until?: string
  free_percent: number
}

export const diskAutopilotKeys = { all: ['disk-autopilot'] as const }

const BASE = '/api/v1/system/disk-autopilot'

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `disk autopilot failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useDiskAutopilot() {
  return useQuery({
    queryKey: diskAutopilotKeys.all,
    queryFn: ({ signal }) =>
      request<DiskAutopilotStatus>(BASE, { signal: readSignal(signal) }),
    retry: false,
  })
}

export function useSetDiskAutopilot() {
  return useApiMutation<unknown, boolean>({
    fn: (enabled) =>
      request(BASE, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ enabled }),
      }),
    invalidate: [diskAutopilotKeys.all],
  })
}

// A preview and a run share one route, so each gets its own mutation state.
export function useRunDiskAutopilot(dryRun: boolean) {
  return useApiMutation<DiskAutopilotResult, void>({
    fn: () =>
      request<DiskAutopilotResult>(
        `${BASE}/run${dryRun ? '?dry_run=true' : ''}`,
        { method: 'POST' },
      ),
    invalidate: dryRun
      ? []
      : [diskAutopilotKeys.all, janitorKeys.status, janitorKeys.runs],
  })
}

// ref: d9bd91b4d7ad
