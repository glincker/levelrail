import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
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
    queryFn: async (): Promise<ConnectInfo> => {
      const res = await fetch('/api/v1/client/connect-info')
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `connect info failed: ${res.status}`),
        )
      }
      return (await res.json()) as ConnectInfo
    },
    retry: false,
  })
}

// ref: 723817f6d356
