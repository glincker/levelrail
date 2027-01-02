// /api/v1/apps/{name}/traces and /tracing (internal/api/traces.go).

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type { TraceSpan, TraceSummary, Tracing } from '../types/traces'
import { pollMs } from '../lib/pollTier'
import { apiRequest } from '@/lib/apiRequest'

export interface TraceFilters {
  errorsOnly: boolean
  minMs: number
  windowMinutes: number
}

export const traceKeys = {
  all: (app: string) => ['traces', app] as const,
  list: (app: string, f: TraceFilters) =>
    [...traceKeys.all(app), 'list', f] as const,
  detail: (app: string, id: string) =>
    [...traceKeys.all(app), 'detail', id] as const,
  tracing: (app: string) => [...traceKeys.all(app), 'tracing'] as const,
}

export function traceListQueryOptions(app: string, f: TraceFilters) {
  return queryOptions({
    queryKey: traceKeys.list(app, f),
    refetchInterval: pollMs('active'),
    queryFn: async ({ signal }) => {
      const q = new URLSearchParams()
      q.set(
        'from',
        new Date(Date.now() - f.windowMinutes * 60_000).toISOString(),
      )
      if (f.errorsOnly) q.set('errors', 'true')
      if (f.minMs > 0) q.set('min_ms', String(f.minMs))
      return apiRequest<TraceSummary[]>(
        `/api/v1/apps/${encodeURIComponent(app)}/traces?${q.toString()}`,
        { signal, fallbackMessage: 'list traces failed' },
      )
    },
  })
}

export function useTraces(app: string, f: TraceFilters) {
  return useQuery(traceListQueryOptions(app, f))
}

export function useTrace(app: string, id: string | null) {
  return useQuery({
    queryKey: traceKeys.detail(app, id ?? ''),
    enabled: id !== null,
    queryFn: async ({ signal }) => {
      return apiRequest<TraceSpan[]>(
        `/api/v1/apps/${encodeURIComponent(app)}/traces/${encodeURIComponent(id ?? '')}`,
        { signal, fallbackMessage: 'get trace failed' },
      )
    },
  })
}

export function useTracing(app: string) {
  return useQuery({
    queryKey: traceKeys.tracing(app),
    queryFn: async ({ signal }) => {
      return apiRequest<Tracing>(
        `/api/v1/apps/${encodeURIComponent(app)}/tracing`,
        { signal, fallbackMessage: 'get tracing failed' },
      )
    },
  })
}

export function useEnableTracing(app: string) {
  const client = useQueryClient()
  return useMutation({
    mutationFn: async () => {
      return apiRequest<Tracing>(
        `/api/v1/apps/${encodeURIComponent(app)}/tracing`,
        { method: 'POST', fallbackMessage: 'enable tracing failed' },
      )
    },
    onSuccess: (data) => {
      client.setQueryData(traceKeys.tracing(app), {
        ...data,
        key: undefined,
        env: undefined,
      })
    },
  })
}

export function useDisableTracing(app: string) {
  const client = useQueryClient()
  return useMutation({
    mutationFn: async () => {
      await apiRequest(`/api/v1/apps/${encodeURIComponent(app)}/tracing`, {
        method: 'DELETE',
        fallbackMessage: 'disable tracing failed',
      })
    },
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: traceKeys.tracing(app) })
    },
  })
}
