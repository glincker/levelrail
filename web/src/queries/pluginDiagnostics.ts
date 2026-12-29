import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pluginKeys } from './plugins'
import { attentionFeedKeys } from './attentionFeed'
import { useApiMutation } from './useApiMutation'
import { methodSignal } from '../lib/apiRequest'

export interface PluginDiagnostics {
  name: string
  state: string
  running: boolean
  last_error: string
  failures: number
  next_retry_at?: string
  captured_at?: string
  output: string[]
  truncated: boolean
  output_withheld: boolean
  exit_code?: number
}

export interface PluginKeyUses {
  key_id: string
  key_name: string
  plugins: { name: string; kind: string; state: string }[]
  fingerprint: string
}

async function request(
  url: string,
  method = 'GET',
  signal?: AbortSignal,
): Promise<Response> {
  const res = await fetch(url, { method, signal: methodSignal(method, signal) })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${method} ${url} failed: ${res.status}`),
    )
  }
  return res
}

const keyPath = (id: string) => `/api/v1/plugin-keys/${encodeURIComponent(id)}`

export function usePluginDiagnostics(name: string | null) {
  return useQuery({
    queryKey: ['plugin-diagnostics', name],
    queryFn: async ({ signal }) => {
      const res = await request(
        `/api/v1/plugin-diagnostics/${encodeURIComponent(name ?? '')}`,
        undefined,
        signal,
      )
      return (await res.json()) as PluginDiagnostics
    },
    enabled: name !== null,
    gcTime: 0,
  })
}

export function usePluginKeyUses(keyId: string | null) {
  return useQuery({
    queryKey: ['plugin-key-uses', keyId],
    queryFn: async ({ signal }) => {
      const res = await request(
        `${keyPath(keyId ?? '')}/uses`,
        undefined,
        signal,
      )
      return (await res.json()) as PluginKeyUses
    },
    enabled: keyId !== null,
    gcTime: 0,
  })
}

// The fingerprint makes the server refuse if the listed plugins changed.
export function useRemovePluginKeyConfirmed() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (v: { keyId: string; fingerprint: string }) => {
      await request(
        `${keyPath(v.keyId)}?confirm_uses=${encodeURIComponent(v.fingerprint)}`,
        'DELETE',
      )
    },
    invalidate: [
      pluginKeys.keys,
      pluginKeys.all,
      attentionFeedKeys.all,
      ['plugin-key-uses'],
    ],
    invalidateOnError: [
      pluginKeys.keys,
      pluginKeys.all,
      attentionFeedKeys.all,
      ['plugin-key-uses'],
    ],
  })
}

// ref: 470002a1a96a
