import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import type { InstanceInfo } from './instance'

// Mirrors internal/api's clientConnectInfoResponse.
export interface ConnectInfo extends InstanceInfo {
  url: string
  url_configured: boolean
  command: string
  certificate: {
    state: 'public' | 'internal' | 'plain_http' | 'unverified'
    fingerprint_sha256?: string
    not_after?: string
  }
}

export function useConnectInfo() {
  return useQuery({
    queryKey: ['client', 'connect-info'] as const,
    queryFn: async ({ signal }): Promise<ConnectInfo> => {
      return apiRequest<ConnectInfo>('/api/v1/client/connect-info', {
        fallbackMessage: 'connect info failed',
        signal,
      })
    },
    retry: false,
  })
}

// ref: 723817f6d356
