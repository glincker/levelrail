import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

// Matches internal/api's threatsResource.
export interface Threat {
  pid: number
  name: string
  path?: string
  cpu_percent: number
  reasons: string[]
  container_id?: string
  container?: string
}

export interface Threats {
  supported: boolean
  threats: Threat[]
}

const path = (nodeId: string) =>
  `/api/v1/nodes/${encodeURIComponent(nodeId)}/threats`

export function useNodeThreats(nodeId: string) {
  return useQuery({
    queryKey: ['node-threats', nodeId],
    queryFn: ({ signal }) =>
      apiRequest<Threats>(path(nodeId), {
        signal,
        fallbackMessage: 'fetch process check failed',
      }),
    retry: false,
  })
}

export function useThreatAction(nodeId: string) {
  return useApiMutation({
    fn: (body: { container_id: string; action: 'stop' | 'isolate' }) =>
      apiRequest<void>(`${path(nodeId)}/actions`, {
        method: 'POST',
        body,
        fallbackMessage: 'container action failed',
      }),
    invalidate: [['node-threats', nodeId]],
  })
}

// ref: e91f7c095b37
