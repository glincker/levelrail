import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../../lib/apiError'

export interface FleetPortRow {
  app: string
  node?: string
  host_port: number
  container_port: number
  protocol: string
  conflict: boolean
}

export interface FleetAuditResource {
  host_ports: FleetPortRow[]
  no_memory_limit: string[]
  no_health_check: string[]
  floating_image_tag: string[]
  single_replica: string[]
}

export interface StartOrderResource {
  stages: string[][]
}

async function getJson<T>(
  url: string,
  what: string,
  signal?: AbortSignal,
): Promise<T> {
  const res = await fetch(url, { signal })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as T
}

export function useFleetAudit() {
  return useQuery({
    queryKey: ['fleet-audit'],
    retry: false,
    queryFn: ({ signal }) =>
      getJson<FleetAuditResource>('/api/v1/fleet-audit', 'audit', signal),
  })
}

export function useStartOrder() {
  return useQuery({
    queryKey: ['start-order'],
    retry: false,
    queryFn: ({ signal }) =>
      getJson<StartOrderResource>('/api/v1/start-order', 'start order', signal),
  })
}

// ref: e861728d39dc
