// Server configuration baseline: preview and accept (internal/api/node_baseline.go).

import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'
import { nodeKeys } from './nodes'

export interface NodeBaselineSection {
  section: string
  readable: boolean
  keeps_previous?: boolean
  added?: string[]
  removed?: string[]
  changed?: string[]
  details?: {
    item: string
    old?: string
    new?: string
    options_changed?: boolean
  }[]
}

export interface NodeBaseline {
  node_id: string
  snapshot_at: string
  accepted_at?: string
  accepted_by?: string
  revision: string
  pending: boolean
  sections: NodeBaselineSection[]
}

const baselineKey = (id: string) =>
  [...nodeKeys.detail(id), 'baseline'] as const

const baselineUrl = (id: string) =>
  `/api/v1/nodes/${encodeURIComponent(id)}/baseline`

async function readBaseline(res: Response): Promise<NodeBaseline> {
  if (res.ok) return (await res.json()) as NodeBaseline
  const body = (await res.json().catch(() => null)) as {
    error?: string
  } | null
  throw new ApiError(
    res.status,
    body?.error ?? `request failed: ${String(res.status)}`,
  )
}

// Null when there is no snapshot, or the caller may not see it.
export function useNodeBaseline(id: string) {
  return useQuery({
    queryKey: baselineKey(id),
    retry: false,
    queryFn: async ({ signal }) => {
      const res = await fetch(baselineUrl(id), { signal: readSignal(signal) })
      if (res.status === 404 || res.status === 403) return null
      return readBaseline(res)
    },
  })
}

export function useAcceptNodeBaseline(id: string) {
  return useApiMutation<NodeBaseline, string>({
    meta: { errorToast: false },
    invalidate: [baselineKey(id)],
    invalidateOnError: [baselineKey(id)],
    fn: async (revision) =>
      readBaseline(
        await fetch(`${baselineUrl(id)}/accept`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ revision }),
        }),
      ),
  })
}

// ref: 0fe635d90a35
