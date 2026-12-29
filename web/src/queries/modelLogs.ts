// Stored model server logs: GET /api/v1/models/{name}/logs.

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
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
    queryFn: async ({ signal }): Promise<LogsResponse> => {
      const query = new URLSearchParams({
        from,
        to,
        limit: String(LINE_LIMIT),
      })
      if (params.q) query.set('q', params.q)
      return apiRequest<LogsResponse>(
        `/api/v1/models/${encodeURIComponent(name)}/logs?${query.toString()}`,
        { fallbackMessage: 'fetch model logs failed', signal },
      )
    },
  })
}

// ref: d02af2cb1fc6
