import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

// Matches internal/api's transferResource.
export interface NodeTransfer {
  tracked: boolean
  period_start: string
  period_end: string
  used_bytes: number
  forecast_bytes?: number
  allowance_gb: number
  billing_day: number
  direction: 'outbound' | 'total'
  warn: boolean
}

export interface TransferPlan {
  allowance_gb: number
  billing_day: number
  direction: 'outbound' | 'total'
}

const path = (nodeId: string) =>
  `/api/v1/nodes/${encodeURIComponent(nodeId)}/transfer`

export function useNodeTransfer(nodeId: string) {
  return useQuery({
    queryKey: ['node-transfer', nodeId],
    queryFn: ({ signal }) =>
      apiRequest<NodeTransfer>(path(nodeId), {
        signal,
        fallbackMessage: 'fetch transfer failed',
      }),
    retry: false,
  })
}

export function useSetTransferPlan(nodeId: string) {
  return useApiMutation({
    fn: (plan: TransferPlan) =>
      apiRequest<NodeTransfer>(path(nodeId), {
        method: 'PUT',
        body: plan,
        fallbackMessage: 'save transfer allowance failed',
      }),
    invalidate: [['node-transfer', nodeId]],
  })
}

// ref: 500ee5142abc
