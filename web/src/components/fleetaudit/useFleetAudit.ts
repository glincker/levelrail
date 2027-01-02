import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../../lib/apiRequest'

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

const getJson = <T>(url: string, what: string, signal?: AbortSignal) =>
  apiRequest<T>(url, { signal, fallbackMessage: `${what} failed` })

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
