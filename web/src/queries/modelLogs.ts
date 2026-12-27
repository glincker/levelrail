// Stored model server logs: GET /api/v1/models/{name}/logs.

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { LogsResponse } from '../types/logs'

const LINE_LIMIT = 1000

export function useModelLogSearch(
  name: string,
  params: { from: Date; to: Date; q: string },
) {
  const from = params.from.toISOString()
  const to = params.to.toISOString()
  return useQuery({
    queryKey: ['models', name, 'log-search', from, to, params.q],
    queryFn: async (): Promise<LogsResponse> => {
      const query = new URLSearchParams({
        from,
        to,
        limit: String(LINE_LIMIT),
      })
      if (params.q) query.set('q', params.q)
      const res = await fetch(
        `/api/v1/models/${encodeURIComponent(name)}/logs?${query.toString()}`,
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `fetch model logs failed: ${res.status}`),
        )
      }
      return (await res.json()) as LogsResponse
    },
  })
}

// ref: d02af2cb1fc6
