import {
  queryOptions,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export const SCAN_GATES = [
  'off',
  'warn',
  'block_on_critical',
  'block_on_high',
] as const
export type ScanGate = (typeof SCAN_GATES)[number]

export interface SupplyChainDefault {
  scan_enabled: boolean
  scan_gate: string
  server_enabled: boolean
}

const URL = '/api/v1/settings/supply-chain'
const KEY = ['settings', 'supply-chain'] as const

export function supplyChainDefaultQueryOptions() {
  return queryOptions({
    queryKey: KEY,
    queryFn: async ({ signal }): Promise<SupplyChainDefault> => {
      return apiRequest<SupplyChainDefault>(URL, {
        fallbackMessage: 'fetch scan policy failed',
        signal,
      })
    },
  })
}

export function useSaveSupplyChainDefault() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: {
      scan_enabled: boolean
      scan_gate: ScanGate
    }) => {
      return apiRequest<SupplyChainDefault>(URL, {
        method: 'PUT',
        body,
        fallbackMessage: 'save scan policy failed',
      })
    },
    onSuccess: (data) => qc.setQueryData(KEY, data),
  })
}
