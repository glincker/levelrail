import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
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

export function useNodeCertFleet() {
  return useQuery({
    queryKey: nodeCertFleetKeys.all,
    queryFn: async ({ signal }): Promise<NodeCertFleet> => {
      return apiRequest<NodeCertFleet>('/api/v1/nodes/certificates', {
        fallbackMessage: 'list node certificates failed',
        signal,
      })
    },
  })
}

export function useBulkRenewNodeCerts() {
  return useApiMutation({
    fn: async (dryRun: boolean): Promise<NodeCertBulkRenew> => {
      return apiRequest<NodeCertBulkRenew>('/api/v1/nodes/certificates/renew', {
        method: 'POST',
        body: { dry_run: dryRun },
        fallbackMessage: 'renew node certificates failed',
      })
    },
    invalidate: [nodeCertFleetKeys.all],
  })
}

// ref: ba58e3570f9a
