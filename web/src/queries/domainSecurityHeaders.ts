import { useQuery } from '@tanstack/react-query'
import type { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export interface SecurityHeaderStatus {
  name: string
  present: boolean
  command?: string
}

export interface SecurityHeadersResult {
  domain: string
  url: string
  checked: boolean
  status?: number
  reason?: 'blocked_address' | 'https_request_failed'
  headers: SecurityHeaderStatus[]
}

export function useDomainSecurityHeaders(app: string, domain: string) {
  return useQuery<SecurityHeadersResult, ApiError>({
    queryKey: ['domain-security-headers', app, domain],
    queryFn: ({ signal }) =>
      apiRequest<SecurityHeadersResult>(
        `/api/v1/apps/${encodeURIComponent(app)}/domains/${encodeURIComponent(domain)}/security-headers`,
        { signal, fallbackMessage: 'fetch security headers failed' },
      ),
    retry: false,
  })
}

// ref: 9a400c123a05
