// GET, POST and DELETE /api/v1/databases/{name}/upgrade-rehearsal
// (internal/api/database_upgrade_rehearsal.go).

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface UpgradeRehearsal {
  database: string
  from_version: string
  to_version: string
  status: 'running' | 'passed' | 'failed' | 'refused'
  refusals?: { code: string; reason: string }[]
  copy_name?: string
  failed_step?: string
  error?: string
  restore_duration_ns?: number
  upgrade_duration_ns?: number
  total_duration_ns?: number
  cleanup_error?: string
  started_at: string
}

// null: none has run yet. 'unavailable': this server cannot rehearse.
export type RehearsalState = UpgradeRehearsal | null | 'unavailable'

const POLL_MS = Number(import.meta.env.VITE_REHEARSAL_POLL_MS) || 5_000

const path = (name: string) =>
  `/api/v1/databases/${encodeURIComponent(name)}/upgrade-rehearsal`

const key = (name: string) => ['upgrade-rehearsal', name] as const

export async function fetchUpgradeRehearsal(
  name: string,
  signal?: AbortSignal,
): Promise<RehearsalState> {
  try {
    return await apiRequest<UpgradeRehearsal>(path(name), {
      fallbackMessage: 'fetch upgrade rehearsal failed',
      signal,
    })
  } catch (error) {
    if (!(error instanceof ApiError)) throw error
    if (error.status === 501) return 'unavailable'
    if (error.status !== 404) throw error
    // The same status means "no run yet" or, on an older server, "no such route".
    return error.message.includes('no rehearsal') ? null : 'unavailable'
  }
}

export function useUpgradeRehearsal(name: string) {
  return useQuery({
    queryKey: key(name),
    queryFn: ({ signal }) => fetchUpgradeRehearsal(name, signal),
    refetchInterval: (query) => {
      const data = query.state.data
      return data && data !== 'unavailable' && data.status === 'running'
        ? POLL_MS
        : false
    },
  })
}

export function useStartUpgradeRehearsal(name: string) {
  return useApiMutation<UpgradeRehearsal, string>({
    fn: (version) =>
      apiRequest<UpgradeRehearsal>(path(name), {
        method: 'POST',
        body: { version },
        fallbackMessage: 'start upgrade rehearsal failed',
      }),
    // A refusal is not stored by the server, so a refetch would not bring it back.
    invalidate: (_version, result) =>
      result.status === 'refused' ? [] : [key(name)],
  })
}

export function useCancelUpgradeRehearsal(name: string) {
  return useApiMutation<void>({
    // The 202 has no body.
    fn: async () => {
      const res = await fetch(path(name), { method: 'DELETE' })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, 'cancel upgrade rehearsal failed'),
        )
      }
    },
    invalidate: [key(name)],
  })
}

// ref: c11868a89fb0
