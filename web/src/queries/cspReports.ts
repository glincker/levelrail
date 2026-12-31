// Recent content security policy violations: GET /api/v1/system/csp-reports.
import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface CspReport {
  directive: string
  blocked: string
  count: number
}

export function useCspReports() {
  return useQuery({
    queryKey: ['csp-reports'] as const,
    queryFn: ({ signal }) =>
      apiRequest<CspReport[]>('/api/v1/system/csp-reports', {
        fallbackMessage: 'load browser reports failed',
        signal,
      }),
  })
}

// ref: 76a14f525833
