// GET /api/v1/doctor/reachability: per-port local listen state and the
// optional dial-back result. Fetched on demand, never on an interval.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { DEDUPE_STALE_MS } from '../lib/queryStale'

export type ReachabilityExternal =
  'not_checked' | 'reachable' | 'unreachable' | 'unknown'

export interface ReachabilityProbe {
  address: string
  listening: boolean
}

export interface ReachabilityPort {
  name: string
  port: number
  loopback_only?: boolean
  listening: boolean
  probes: ReachabilityProbe[] | null
  external: ReachabilityExternal
  /** Plain-words next step, set on a blocked port. */
  advice?: string
}

export type ReachabilityVerdict =
  'direct' | 'forward_ports' | 'carrier_nat' | 'not_listening' | 'not_checked'

export interface ReachabilityReport {
  status: 'ok' | 'warn' | 'fail' | 'unknown'
  message: string
  ports: ReachabilityPort[] | null
  dialback_enabled: boolean
  dialback_error?: string
  firewall?: string
  /** Absent on a server older than the verdict field. */
  verdict?: ReachabilityVerdict
  next_step?: string
}

export const doctorReachabilityKeys = {
  all: ['doctor-reachability'] as const,
}

export async function fetchDoctorReachability(
  signal?: AbortSignal,
): Promise<ReachabilityReport> {
  return apiRequest<ReachabilityReport>('/api/v1/doctor/reachability', {
    fallbackMessage: 'fetch reachability failed',
    signal,
  })
}

export function doctorReachabilityQueryOptions() {
  return queryOptions({
    queryKey: doctorReachabilityKeys.all,
    queryFn: ({ signal }) => fetchDoctorReachability(signal),
    staleTime: DEDUPE_STALE_MS,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    retry: false,
  })
}

export function useDoctorReachability() {
  return useQuery(doctorReachabilityQueryOptions())
}
