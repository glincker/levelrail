import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

// Matches internal/api's pluginChannelKind.
export interface PluginChannelKind {
  name: string
  description: string
  running: boolean
}

async function fetchPluginChannelKinds(): Promise<PluginChannelKind[]> {
  const res = await fetch('/api/v1/plugin-channel-kinds')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch plugin kinds failed: ${res.status}`),
    )
  }
  return ((await res.json()) as PluginChannelKind[] | null) ?? []
}

export function pluginChannelKindsQueryOptions() {
  return queryOptions({
    queryKey: ['plugin-channel-kinds'] as const,
    queryFn: fetchPluginChannelKinds,
    retry: false,
  })
}

// ref: 2ba19ca89ea4
