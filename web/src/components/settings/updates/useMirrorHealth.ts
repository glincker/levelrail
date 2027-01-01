import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../../../lib/apiRequest'

// Matches mirrorHealth in internal/api/system_mirrors.go.
export interface MirrorHealth {
  entry: string
  ok: boolean
  tag?: string
  latency_ms: number
  behind: boolean
  error?: string
}

export interface MirrorHealthResponse {
  channel: string
  mirrors: MirrorHealth[]
}

export function useMirrorHealth() {
  return useQuery({
    queryKey: ['system-mirrors'],
    retry: false,
    queryFn: async (): Promise<MirrorHealthResponse> => {
      const body = await apiRequest<Partial<MirrorHealthResponse>>(
        '/api/v1/system/mirrors',
        { fallbackMessage: 'fetch mirrors failed' },
      )
      return { channel: body.channel ?? '', mirrors: body.mirrors ?? [] }
    },
  })
}

// ref: 0ce953c3723c
