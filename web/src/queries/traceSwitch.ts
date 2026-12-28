// /api/v1/apps/{name}/tracing/switch (internal/api/trace_switch.go).

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pollMs } from '../lib/pollTier'
import type { TraceSwitch } from '../types/traces'
import { traceKeys } from './traces'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface TraceSwitchChoice {
  runtime: string
  endpoint: string
}

function switchUrl(app: string, q?: URLSearchParams): string {
  const base = `/api/v1/apps/${encodeURIComponent(app)}/tracing/switch`
  const s = q?.toString()
  return s ? `${base}?${s}` : base
}

async function readSwitch(res: Response, what: string): Promise<TraceSwitch> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as TraceSwitch
}

export function useTraceSwitch(app: string, choice: TraceSwitchChoice) {
  return useQuery({
    queryKey: [...traceKeys.all(app), 'switch', choice] as const,
    queryFn: async ({ signal }) => {
      const q = new URLSearchParams()
      if (choice.runtime) q.set('runtime', choice.runtime)
      if (choice.endpoint) q.set('endpoint', choice.endpoint)
      return readSwitch(
        await fetch(switchUrl(app, q), { signal: readSignal(signal) }),
        'get tracing switch',
      )
    },
    // Poll only while waiting for the first span.
    refetchInterval: (query) =>
      query.state.data?.enabled && !query.state.data.spans?.arrived
        ? pollMs('active')
        : false,
  })
}

export function useSetTraceSwitch(app: string) {
  return useApiMutation({
    fn: async (v: TraceSwitchChoice & { on: boolean; confirm: boolean }) => {
      if (!v.on) {
        const q = new URLSearchParams()
        if (v.confirm) q.set('confirm', 'true')
        return readSwitch(
          await fetch(switchUrl(app, q), { method: 'DELETE' }),
          'turn off tracing',
        )
      }
      return readSwitch(
        await fetch(switchUrl(app), {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            runtime: v.runtime || undefined,
            endpoint: v.endpoint || undefined,
            confirm: v.confirm || undefined,
          }),
        }),
        'turn on tracing',
      )
    },
    invalidate: [traceKeys.all(app)],
  })
}

// ref: 26ad60232dc2
