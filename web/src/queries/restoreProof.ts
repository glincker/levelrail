// GET /api/v1/apps/{name}/restore-proof and the drills that feed it
// (internal/api/app_restore_proof.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export type RestoreProofState =
  'proven' | 'stale' | 'failing' | 'never' | 'none' | 'not_applicable'

export interface RestoreProofResource {
  kind: string
  name: string
  state: RestoreProofState
  last_passed_at?: string
  last_drill_at?: string
  last_drill_status?: string
  latest_backup_id?: string
  recovery_ms?: number
  recovery_at?: string
  recovery_source?: string
  recovery_stale?: boolean
  data_window_seconds?: number
  data_backup_at?: string
  data_stale?: boolean
}

export interface RestoreProof {
  app: string
  state: RestoreProofState
  proven: number
  total: number
  last_proven_at?: string
  interval_hours: number
  local_only?: boolean
  recovery_ms?: number
  recovery_basis?: 'measured' | 'sum_of_separate_restores'
  data_window_seconds?: number
  resources: RestoreProofResource[]
}

const POLL_MS = Number(import.meta.env.VITE_RESTORE_PROOF_POLL_MS) || 5_000

export const restoreProofKeys = {
  app: (name: string) => ['restore-proof', name] as const,
}

export async function fetchRestoreProof(
  name: string,
  signal?: AbortSignal,
): Promise<RestoreProof> {
  const body = await apiRequest<RestoreProof>(
    `/api/v1/apps/${encodeURIComponent(name)}/restore-proof`,
    { fallbackMessage: 'fetch restore proof failed', signal },
  )
  return { ...body, resources: body.resources ?? [] }
}

export function restoreProofQueryOptions(name: string, polling: boolean) {
  return queryOptions({
    queryKey: restoreProofKeys.app(name),
    queryFn: ({ signal }) => fetchRestoreProof(name, signal),
    refetchInterval: polling ? POLL_MS : false,
  })
}

export function useRestoreProof(name: string, polling: boolean) {
  return useQuery(restoreProofQueryOptions(name, polling))
}

/** Starts one drill per resource that has a backup; returns how many started. */
export function useRunAppDrill(name: string) {
  return useApiMutation<number, RestoreProofResource[]>({
    fn: async (resources) => {
      let started = 0
      for (const r of resources) {
        if (!r.latest_backup_id) continue
        const res = await fetch('/api/v1/backups/drills', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ backup_id: r.latest_backup_id }),
        })
        if (!res.ok) {
          throw new ApiError(
            res.status,
            await readErrorMessage(res, 'start restore drill failed'),
          )
        }
        started += 1
      }
      return started
    },
    invalidate: [restoreProofKeys.app(name)],
  })
}

// ref: 83b78f1d771d
