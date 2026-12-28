import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface MacReadiness {
  applies: boolean
  checks: {
    code: string
    name: string
    status: 'ok' | 'warn' | 'fail' | 'unknown'
    message: string
    fix?: string
  }[]
}

export function useMacReadiness() {
  return useQuery({
    queryKey: ['mac-readiness'],
    queryFn: ({ signal }) =>
      apiRequest<MacReadiness>('/api/v1/system/mac-readiness', {
        signal,
        fallbackMessage: 'fetch mac readiness failed',
      }),
    retry: false,
  })
}

// ref: 45ba617f3965
