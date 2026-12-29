// Query keys, fetchers and hooks for alert routing rules (internal/api/alert_routing.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useInvalidatingMutation } from '../lib/useInvalidatingMutation'
import type {
  AlertRoute,
  AlertRoutePreview,
  AlertRoutePreviewParams,
  AlertRouteRequest,
} from '../types/alertRoutes'
import { readSignal } from '../lib/apiRequest'

export const alertRouteKeys = {
  all: ['alert-routes'] as const,
  list: () => [...alertRouteKeys.all, 'list'] as const,
  preview: (p: AlertRoutePreviewParams) =>
    [...alertRouteKeys.all, 'preview', p] as const,
}

const BASE = '/api/v1/alert-routes'
const PREVIEW_PARAMS = ['app', 'severity', 'kind', 'rule_channel_id'] as const
const routePath = (id: string) => `${BASE}/${encodeURIComponent(id)}`

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `alert routes request failed: ${res.status}`),
    )
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

function jsonInit(method: string, body: AlertRouteRequest): RequestInit {
  return {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  }
}

export function alertRouteListQueryOptions() {
  return queryOptions({
    queryKey: alertRouteKeys.list(),
    queryFn: ({ signal }) =>
      request<AlertRoute[]>(BASE, { signal: readSignal(signal) }),
  })
}

export function useAlertRoutes() {
  return useQuery(alertRouteListQueryOptions())
}

export function useSaveAlertRoute() {
  return useInvalidatingMutation({
    mutationFn: ({ id, body }: { id?: string; body: AlertRouteRequest }) =>
      id
        ? request<AlertRoute>(routePath(id), jsonInit('PUT', body))
        : request<AlertRoute>(BASE, jsonInit('POST', body)),
    invalidate: () => [alertRouteKeys.all],
  })
}

// Sequential on purpose: there is no reorder endpoint, and a failure stops the rest.
export function useReorderAlertRoutes() {
  return useInvalidatingMutation({
    mutationFn: async (changed: AlertRoute[]) => {
      for (const route of changed) {
        await request<AlertRoute>(
          routePath(route.id),
          jsonInit('PUT', toAlertRouteRequest(route)),
        )
      }
    },
    invalidate: () => [alertRouteKeys.all],
  })
}

export function useDeleteAlertRoute() {
  return useInvalidatingMutation({
    mutationFn: (id: string) =>
      request<undefined>(routePath(id), { method: 'DELETE' }),
    invalidate: () => [alertRouteKeys.all],
  })
}

export function useAlertRoutePreview(params: AlertRoutePreviewParams | null) {
  return useQuery({
    queryKey: alertRouteKeys.preview(params ?? {}),
    queryFn: ({ signal }) => {
      const q = new URLSearchParams()
      for (const k of PREVIEW_PARAMS) {
        const v = params?.[k]
        if (v) q.set(k, v)
      }
      return request<AlertRoutePreview>(`${BASE}/preview?${q.toString()}`, {
        signal: readSignal(signal),
      })
    },
    enabled: params !== null,
    retry: false,
  })
}

export function toAlertRouteRequest(r: AlertRoute): AlertRouteRequest {
  return {
    name: r.name,
    position: r.position,
    enabled: r.enabled,
    default: r.default,
    continue: r.continue,
    app: r.app ?? '',
    project_id: r.project_id ?? '',
    team_id: r.team_id ?? '',
    severity: r.severity ?? '',
    kind: r.kind ?? '',
    channel_id: r.channel_id,
  }
}

// Routes whose position must change after moving one non default route by delta.
export function reorderedRoutes(
  routes: AlertRoute[],
  id: string,
  delta: -1 | 1,
): AlertRoute[] {
  const order = routes.filter((r) => !r.default)
  const from = order.findIndex((r) => r.id === id)
  const to = from + delta
  const a = order[from]
  const b = order[to]
  if (!a || !b) return []
  order[from] = b
  order[to] = a
  return order.flatMap((r, i) => {
    const position = (i + 1) * 10
    return r.position === position ? [] : [{ ...r, position }]
  })
}

// ref: ccf0d959d668
