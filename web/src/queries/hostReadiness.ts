import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface HostReadinessResult {
  check: string
  status: 'ok' | 'warn' | 'unknown' | 'not_applicable'
  value: string
  want: string
  message: string
  fix?: string
}

export interface HostReadinessReport {
  platform: string
  results: HostReadinessResult[]
}

export function useHostReadiness(enabled: boolean) {
  return useQuery({
    queryKey: ['doctor', 'host-readiness'],
    queryFn: ({ signal }) =>
      apiRequest<HostReadinessReport>('/api/v1/doctor/host-readiness', {
        fallbackMessage: 'load host readiness failed',
        signal,
      }),
    enabled,
  })
}

// ref: 36474f56a4bc
