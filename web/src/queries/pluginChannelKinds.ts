import { queryOptions } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

// Matches internal/api's pluginChannelKind.
export interface PluginChannelKind {
  name: string
  description: string
  running: boolean
}

async function fetchPluginChannelKinds(
  signal?: AbortSignal,
): Promise<PluginChannelKind[]> {
  return (
    (await apiRequest<PluginChannelKind[] | null>(
      '/api/v1/plugin-channel-kinds',
      { fallbackMessage: 'fetch plugin kinds failed', signal },
    )) ?? []
  )
}

export function pluginChannelKindsQueryOptions() {
  return queryOptions({
    queryKey: ['plugin-channel-kinds'] as const,
    queryFn: ({ signal }) => fetchPluginChannelKinds(signal),
    retry: false,
  })
}

// ref: 2ba19ca89ea4
