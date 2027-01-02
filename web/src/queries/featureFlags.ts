// Query-key factory and fetchers for GET/POST/PUT/DELETE
// /api/v1/apps/{name}/flags[/{id}] (internal/api/feature_flags.go). Kept
// in its own module for the same reason queries/scheduledTasks.ts is: a
// genuinely different resource shape than AppDetail, nested under the
// same app name.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  FeatureFlag,
  FeatureFlagEvaluation,
  FeatureFlagRequest,
} from '../types/featureFlags'
import { appKeys } from './apps'
import { batchState, useAppNames } from './appFanOut'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export const featureFlagKeys = {
  fleet: [...appKeys.all, 'fleet', 'flags'] as const,
  all: (appName: string) => [...appKeys.detail(appName), 'flags'] as const,
  list: (appName: string) => [...featureFlagKeys.all(appName), 'list'] as const,
}

export async function fetchFeatureFlags(
  appName: string,
  signal?: AbortSignal,
): Promise<FeatureFlag[]> {
  return (
    (await apiRequest<FeatureFlag[] | null>(
      `/api/v1/apps/${encodeURIComponent(appName)}/flags`,
      { fallbackMessage: 'fetch feature flags failed', signal },
    )) ?? []
  )
}

export function featureFlagListQueryOptions(appName: string) {
  return queryOptions({
    queryKey: featureFlagKeys.list(appName),
    queryFn: ({ signal }) => fetchFeatureFlags(appName, signal),
  })
}

export function useFeatureFlags(appName: string) {
  return useQuery(featureFlagListQueryOptions(appName))
}

// Attributes travel in a header so they never appear in a URL or access log.
export async function evaluateFeatureFlag(
  key: string,
  { environment, identifier, attributes }: FeatureFlagEvaluation,
): Promise<boolean> {
  const query = new URLSearchParams()
  if (environment) query.set('environment', environment)
  if (identifier) query.set('identifier', identifier)
  const search = query.size > 0 ? `?${query.toString()}` : ''
  const header = new URLSearchParams(attributes).toString()
  const res = await fetch(
    `/api/v1/flags/evaluate/${encodeURIComponent(key)}${search}`,
    header ? { headers: { 'X-Flag-Attributes': header } } : undefined,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `evaluate feature flag failed: ${res.status}`,
      ),
    )
  }
  return ((await res.json()) as { enabled: boolean }).enabled
}

export function useEvaluateFeatureFlag(key: string) {
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (input: FeatureFlagEvaluation) =>
      evaluateFeatureFlag(key, input),
  })
}

export async function createFeatureFlag(
  appName: string,
  req: FeatureFlagRequest,
): Promise<FeatureFlag> {
  return apiRequest<FeatureFlag>(
    `/api/v1/apps/${encodeURIComponent(appName)}/flags`,
    {
      method: 'POST',
      body: req,
      fallbackMessage: 'create feature flag failed',
    },
  )
}

export function useCreateFeatureFlag(appName: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (req: FeatureFlagRequest) => createFeatureFlag(appName, req),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: featureFlagKeys.list(appName),
      })
      void queryClient.invalidateQueries({ queryKey: featureFlagKeys.fleet })
    },
  })
}

export async function updateFeatureFlag(
  appName: string,
  id: string,
  req: FeatureFlagRequest,
): Promise<FeatureFlag> {
  return apiRequest<FeatureFlag>(
    `/api/v1/apps/${encodeURIComponent(appName)}/flags/${encodeURIComponent(id)}`,
    { method: 'PUT', body: req, fallbackMessage: 'update feature flag failed' },
  )
}

export function useUpdateFeatureFlag(appName: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ id, req }: { id: string; req: FeatureFlagRequest }) =>
      updateFeatureFlag(appName, id, req),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: featureFlagKeys.list(appName),
      })
      void queryClient.invalidateQueries({ queryKey: featureFlagKeys.fleet })
    },
  })
}

export async function deleteFeatureFlag(
  appName: string,
  id: string,
): Promise<void> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/flags/${encodeURIComponent(id)}`,
    { method: 'DELETE' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `delete feature flag failed: ${res.status}`),
    )
  }
}

export function useDeleteFeatureFlag(appName: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (id: string) => deleteFeatureFlag(appName, id),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: featureFlagKeys.list(appName),
      })
      void queryClient.invalidateQueries({ queryKey: featureFlagKeys.fleet })
    },
  })
}

export interface FleetFlag {
  key: string
  apps: { app: string; flag: FeatureFlag }[]
}

async function fetchFleetFeatureFlags(
  signal?: AbortSignal,
): Promise<Record<string, FeatureFlag[]>> {
  const body = await apiRequest<{ apps: Record<string, FeatureFlag[]> }>(
    '/api/v1/apps-feature-flags',
    { fallbackMessage: 'fetch feature flags failed', signal },
  )
  return body.apps
}

export function useFleetFeatureFlags() {
  const { apps, names } = useAppNames()
  const fleet = useQuery({
    queryKey: featureFlagKeys.fleet,
    queryFn: ({ signal }) => fetchFleetFeatureFlags(signal),
    retry: false,
    staleTime: 60_000,
  })
  const byKey = new Map<string, FleetFlag>()
  for (const [app, appFlags] of Object.entries(fleet.data ?? {}).sort(
    ([a], [b]) => a.localeCompare(b),
  )) {
    for (const flag of appFlags) {
      const entry = byKey.get(flag.key) ?? { key: flag.key, apps: [] }
      entry.apps.push({ app, flag })
      byKey.set(flag.key, entry)
    }
  }
  const flags = [...byKey.values()].sort((a, b) => a.key.localeCompare(b.key))
  return { apps, flags, state: batchState(fleet, names.length) }
}
