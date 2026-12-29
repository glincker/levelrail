// GET/PUT /api/v1/settings/observability
// (internal/api/observability_settings.go's observabilitySettingsResource).

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export const observabilitySettingsKeys = {
  all: ['observability-settings'] as const,
}

// ObservabilitySettings mirrors observabilitySettingsResource exactly.
// remote_read_path is server-generated (the real address
// handlePrometheusRead serves), never sent on PUT.
export interface ObservabilitySettings {
  external_dashboard_url: string
  remote_read_path: string
}

export async function fetchObservabilitySettings(
  signal?: AbortSignal,
): Promise<ObservabilitySettings> {
  return apiRequest<ObservabilitySettings>('/api/v1/settings/observability', {
    fallbackMessage: 'fetch observability settings failed',
    signal,
  })
}

export function observabilitySettingsQueryOptions() {
  return queryOptions({
    queryKey: observabilitySettingsKeys.all,
    queryFn: ({ signal }) => fetchObservabilitySettings(signal),
    staleTime: 60_000,
  })
}

export function useObservabilitySettings() {
  return useSuspenseQuery(observabilitySettingsQueryOptions())
}

// Plain useQuery, not suspense: this backs ViewInGrafanaLink, a small
// addition rendered inline on the app/node metrics dashboards, the same
// "must never take down the page it lives in" shape useActivityEvents
// (queries/activity.ts) already establishes for an optional signal.
// retry: false so a real outage doesn't hammer this on every chart render.
export function useObservabilitySettingsOptional() {
  return useQuery({ ...observabilitySettingsQueryOptions(), retry: false })
}

export async function updateObservabilitySettings(
  settings: Pick<ObservabilitySettings, 'external_dashboard_url'>,
): Promise<ObservabilitySettings> {
  return apiRequest<ObservabilitySettings>('/api/v1/settings/observability', {
    method: 'PUT',
    body: settings,
    fallbackMessage: 'update observability settings failed',
  })
}

export function useUpdateObservabilitySettings() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: updateObservabilitySettings,
    onSuccess: (updated) => {
      queryClient.setQueryData(observabilitySettingsKeys.all, updated)
    },
  })
}
