import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { isUsageMode, type UsageMode } from '../lib/usage/modes'

// The server's guess of where it runs: internal/api/mode_suggestion.go.
const ENDPOINT = '/api/v1/system/mode-suggestion'

export interface ModeSuggestion {
  /** null when there is not enough to preselect one. */
  mode: UsageMode | null
  reasonCode: string
  reason: string
}

export async function fetchModeSuggestion(
  signal?: AbortSignal,
): Promise<ModeSuggestion | null> {
  const res = await fetch(ENDPOINT, { signal })
  if (res.status === 403 || res.status === 404 || res.status === 501)
    return null
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `mode detection failed: ${res.status}`),
    )
  }
  const body = (await res.json()) as {
    mode?: unknown
    reason_code?: string
    reason?: string
  } | null
  return {
    mode: isUsageMode(body?.mode) ? body.mode : null,
    reasonCode: body?.reason_code ?? '',
    reason: body?.reason ?? '',
  }
}

export function modeSuggestionQueryOptions(enabled: boolean) {
  return queryOptions({
    queryKey: ['mode-suggestion'] as const,
    queryFn: ({ signal }) => fetchModeSuggestion(signal),
    staleTime: Infinity,
    retry: false,
    enabled,
  })
}

// ref: 17609aa4a7d3
