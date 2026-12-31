// Fleet TLS report (GET /api/v1/domains/tls-report).
import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export type TlsStatus = 'ok' | 'warn' | 'fail' | 'unknown'

export interface TlsIssue {
  code: string
  severity: TlsStatus
  fix: string
}

export interface TlsRow {
  domain: string
  app: string
  status: TlsStatus
  versions: string[]
  chain: string[]
  days_left?: number
  issues: TlsIssue[]
}

export interface TlsReport {
  domains: TlsRow[]
  policy_min: string
  skipped: number
  checked_at: string
}

// The check makes outbound handshakes, so it runs only when asked.
export function useTlsReport() {
  return useQuery({
    queryKey: ['domain-tls-report'],
    queryFn: ({ signal }) =>
      apiRequest<TlsReport>('/api/v1/domains/tls-report', {
        fallbackMessage: 'fetch TLS report failed',
        signal,
      }),
    enabled: false,
    retry: false,
  })
}
