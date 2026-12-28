import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

// Matches internal/api's kernelEventsResource.
export interface KernelEvent {
  kind: 'oom_kill' | 'disk_error' | 'read_only_remount'
  at: string
  count: number
  process?: string
  container?: string
  app?: string
  device?: string
  message: string
}

export interface KernelEvents {
  available: boolean
  reason?: string
  since: string
  events: KernelEvent[]
}

export function useKernelEvents(nodeId: string, poll = true) {
  return useQuery({
    queryKey: ['kernel-events', nodeId],
    queryFn: ({ signal }) =>
      apiRequest<KernelEvents>(
        `/api/v1/nodes/${encodeURIComponent(nodeId)}/kernel-events`,
        { signal, fallbackMessage: 'fetch kernel faults failed' },
      ),
    refetchInterval: poll ? 60_000 : false,
    retry: false,
  })
}

// ref: fd8a99c875c2
