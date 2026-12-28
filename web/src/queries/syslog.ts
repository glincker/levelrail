import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

// Matches internal/api's syslogResource.
export interface SyslogStatus {
  listening?: string
  error?: string
  received: number
  dropped_source: number
  dropped_rate: number
  senders: { address: string; last_seen: string }[]
}

export interface SyslogLine {
  app: string
  message: string
  timestamp: string
}

export function useSyslogStatus() {
  return useQuery({
    queryKey: ['syslog'],
    queryFn: ({ signal }) =>
      apiRequest<SyslogStatus>('/api/v1/syslog', {
        signal,
        fallbackMessage: 'fetch syslog status failed',
      }),
    refetchInterval: 15_000,
    retry: false,
  })
}

// Newest lines from LAN devices over the last hour, filtered by text.
export function useSyslogLines(q: string, enabled: boolean) {
  return useQuery({
    queryKey: ['syslog', 'lines', q],
    queryFn: ({ signal }) => {
      const params = new URLSearchParams({
        source: 'syslog',
        limit: '100',
        from: new Date(Date.now() - 3_600_000).toISOString(),
        to: new Date().toISOString(),
      })
      if (q) params.set('q', q)
      return apiRequest<{ entries: SyslogLine[] }>(
        `/api/v1/logs/search?${params.toString()}`,
        { signal, fallbackMessage: 'search syslog failed' },
      )
    },
    enabled,
    retry: false,
  })
}

// ref: 6fa8b495190b
