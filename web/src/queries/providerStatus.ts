import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface ProviderStatus {
  provider: 'github' | 'cloudflare' | 'digitalocean'
  description: string
  url: string
  degraded: boolean
}

export function useProviderStatus() {
  return useQuery({
    queryKey: ['provider-status'],
    queryFn: ({ signal }) =>
      apiRequest<{ enabled: boolean; providers: ProviderStatus[] }>(
        '/api/v1/provider-status',
        { signal, fallbackMessage: 'fetch provider status failed' },
      ),
    refetchInterval: 300_000,
    retry: false,
  })
}

// ref: ad12bd20589e
