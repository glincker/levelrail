// Replacing many certificates at once, /api/v1/tls/rotate (root only). Keys are input only.
import { queryOptions } from '@tanstack/react-query'
import { certificatesKeys } from './certificates'
import {
  ensureOk,
  getJSON,
  retry,
  sendJSON,
  tlsLibraryKeys,
  type SwapHostResult,
} from './tlsLibrary'
import { useApiMutation } from './useApiMutation'

export interface RotateSelection {
  library?: string[]
  domains?: string[]
  issuer?: string
  key_fingerprint?: string
  all?: boolean
}

export type RotateAction =
  'company_ca_request' | 'replace_upload' | 'reissue_acme' | 'upload_needed'

export type RotateItemStatus =
  | 'planned'
  | 'running'
  | 'done'
  | 'pending'
  | 'failed'
  | 'rolled_back'
  | 'skipped'

export interface RotateItem {
  kind: 'library' | 'domain_custom' | 'acme_host'
  id: string
  name: string
  action: RotateAction
  hosts: string[]
  risk: 'low' | 'medium'
  issuer?: string
  key_fingerprint?: string
  status: RotateItemStatus
  detail?: string
  task?: string
  request_id?: string
  rolled_back?: boolean
  swap_check?: SwapHostResult[] | null
}

export interface RotatePlan {
  items: RotateItem[]
  summary: {
    total: number
    by_action: Record<string, number>
    hosts_at_risk: string[]
    pending_tasks: number
  }
}

export interface RotateJob {
  id: string
  status: 'running' | 'done' | 'needs_action' | 'failed'
  items: RotateItem[]
}

export interface RotateFiles {
  cert: string
  key: string
}

export interface RotateApply {
  selection: RotateSelection
  files: Record<string, RotateFiles>
  continueOnError: boolean
  confirmLostHosts: boolean
}

const BASE = '/api/v1/tls/rotate'
const POLL_MS = 1000

export const tlsRotateKeys = {
  plan: (selection: RotateSelection, uploads: string[]) =>
    ['tls-rotate', 'plan', selection, uploads] as const,
  job: (id: string | null) => ['tls-rotate', 'job', id] as const,
}

export function rotatePlanQueryOptions(
  selection: RotateSelection | null,
  uploads: string[],
) {
  return queryOptions({
    queryKey: tlsRotateKeys.plan(selection ?? {}, uploads),
    enabled: selection !== null,
    queryFn: async ({ signal }) => {
      const res = await ensureOk(
        await fetch(`${BASE}/plan`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ ...selection, uploads }),
          signal,
        }),
        'plan rotation',
      )
      return (await res.json()) as RotatePlan
    },
    retry,
    staleTime: 0,
  })
}

export function rotateJobQueryOptions(id: string | null) {
  return queryOptions({
    queryKey: tlsRotateKeys.job(id),
    enabled: id !== null,
    queryFn: ({ signal }) =>
      getJSON<RotateJob>(`${BASE}/${id ?? ''}`, 'fetch rotation', signal),
    refetchInterval: (query) =>
      query.state.data?.status === 'running' ? POLL_MS : false,
  })
}

// gcTime 0: the variables hold private keys, so drop them with the observer.
export function useApplyRotate() {
  return useApiMutation({
    meta: { errorToast: false },
    gcTime: 0,
    fn: async (v: RotateApply) => {
      const replacements = Object.fromEntries(
        Object.entries(v.files).map(([id, f]) => [
          id,
          { cert: f.cert, key: f.key },
        ]),
      )
      const res = await ensureOk(
        await sendJSON(`${BASE}/apply`, 'POST', {
          ...v.selection,
          replacements,
          continue_on_error: v.continueOnError,
          confirm_lost_hosts: v.confirmLostHosts,
        }),
        'rotate certificates',
      )
      return (await res.json()) as RotateJob
    },
    invalidate: [tlsLibraryKeys.all, certificatesKeys.all],
  })
}

// ref: 6844726ce591
