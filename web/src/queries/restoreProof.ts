// GET /api/v1/apps/{name}/restore-proof and the drills that feed it
// (internal/api/app_restore_proof.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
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
}

export interface RestoreProof {
  app: string
  state: RestoreProofState
  proven: number
  total: number
  last_proven_at?: string
  interval_hours: number
  local_only?: boolean
  resources: RestoreProofResource[]
}

const POLL_MS = Number(import.meta.env.VITE_RESTORE_PROOF_POLL_MS) || 5_000

export const restoreProofKeys = {
  app: (name: string) => ['restore-proof', name] as const,
}

export async function fetchRestoreProof(name: string): Promise<RestoreProof> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(name)}/restore-proof`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch restore proof failed: ${res.status}`),
    )
  }
  const body = (await res.json()) as RestoreProof
  return { ...body, resources: body.resources ?? [] }
}

export function restoreProofQueryOptions(name: string, polling: boolean) {
  return queryOptions({
    queryKey: restoreProofKeys.app(name),
    queryFn: () => fetchRestoreProof(name),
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
