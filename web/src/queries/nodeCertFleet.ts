import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

export interface NodeCertFleetRow {
  kind: 'ca' | 'node'
  node_id?: string
  name: string
  state: string
  not_after?: string
  days_remaining?: number
  renewal_state: 'ok' | 'due' | 'failing'
  consecutive_failures?: number
}

export interface NodeCertFleet {
  warning_days: number
  critical_days: number
  certificates: NodeCertFleetRow[]
}

export interface NodeCertBulkRenewItem {
  node_id: string
  name: string
  action: 'would_renew' | 'requested' | 'skipped'
  reason?: string
}

export interface NodeCertBulkRenew {
  dry_run: boolean
  requested: number
  items: NodeCertBulkRenewItem[]
}

export const nodeCertFleetKeys = {
  all: ['node-cert-fleet'] as const,
}

async function fail(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export function useNodeCertFleet() {
  return useQuery({
    queryKey: nodeCertFleetKeys.all,
    queryFn: async (): Promise<NodeCertFleet> => {
      const res = await fetch('/api/v1/nodes/certificates')
      if (!res.ok) return fail(res, 'list node certificates')
      return (await res.json()) as NodeCertFleet
    },
  })
}

export function useBulkRenewNodeCerts() {
  return useApiMutation({
    fn: async (dryRun: boolean): Promise<NodeCertBulkRenew> => {
      const res = await fetch('/api/v1/nodes/certificates/renew', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ dry_run: dryRun }),
      })
      if (!res.ok) return fail(res, 'renew node certificates')
      return (await res.json()) as NodeCertBulkRenew
    },
    invalidate: [nodeCertFleetKeys.all],
  })
}

// ref: ba58e3570f9a
