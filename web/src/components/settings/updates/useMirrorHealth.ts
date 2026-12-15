import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../../../lib/apiError'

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
      const res = await fetch('/api/v1/system/mirrors')
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `fetch mirrors failed: ${res.status}`),
        )
      }
      const body = (await res.json()) as Partial<MirrorHealthResponse>
      return { channel: body.channel ?? '', mirrors: body.mirrors ?? [] }
    },
  })
}

// ref: 0ce953c3723c
