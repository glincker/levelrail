// Delivery tab data: the merged app timeline (cursor paged) and the app's connection bindings.

import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '../lib/pollTier'
import type {
  AppBindingsData,
  AppBindingsResponse,
  TimelinePage,
} from '../types/appDelivery'

export const appDeliveryKeys = {
  all: ['appDelivery'] as const,
  list: (app: string) => [...appDeliveryKeys.all, 'list', app] as const,
  bindings: (app: string) => [...appDeliveryKeys.all, 'bindings', app] as const,
}

export const TIMELINE_PAGE_SIZE = 50

// The Delivery tab refreshes on the shared "active" cadence; react-query pauses it in hidden tabs.
export function deliveryRefreshMs(): number {
  return pollMs('active')
}

async function getJson<T>(
  url: string,
  what: string,
  signal?: AbortSignal,
): Promise<T> {
  return apiRequest<T>(url, { fallbackMessage: `${what} failed`, signal })
}

// A null body or null items is an empty page, never a crash.
export async function fetchTimelinePage(
  app: string,
  before?: string,
  signal?: AbortSignal,
): Promise<TimelinePage> {
  const q = new URLSearchParams({ limit: String(TIMELINE_PAGE_SIZE) })
  if (before) q.set('before', before)
  const body = await getJson<Partial<TimelinePage> | null>(
    `/api/v1/apps/${encodeURIComponent(app)}/timeline?${q.toString()}`,
    'fetch app timeline',
    signal,
  )
  return {
    items: body?.items ?? [],
    next_cursor: body?.next_cursor || undefined,
  }
}

// An older server without `resolved` falls back to the app's own rows.
export async function fetchAppBindings(
  app: string,
  signal?: AbortSignal,
): Promise<AppBindingsData> {
  const body = await getJson<AppBindingsResponse | null>(
    `/api/v1/apps/${encodeURIComponent(app)}/bindings`,
    'fetch app bindings',
    signal,
  )
  const bindings = body?.bindings ?? []
  return { bindings, resolved: body?.resolved ?? bindings }
}

export function useAppDelivery(app: string) {
  return useInfiniteQuery({
    queryKey: appDeliveryKeys.list(app),
    queryFn: ({ signal, pageParam }) =>
      fetchTimelinePage(app, pageParam, signal),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor,
    refetchInterval: deliveryRefreshMs(),
    enabled: app !== '',
  })
}

export function useAppBindings(app: string) {
  return useQuery({
    queryKey: appDeliveryKeys.bindings(app),
    queryFn: ({ signal }) => fetchAppBindings(app, signal),
    refetchInterval: deliveryRefreshMs(),
    enabled: app !== '',
  })
}
