import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pluginKeys } from './plugins'
import { useApiMutation } from './useApiMutation'
import { methodSignal } from '../lib/apiRequest'

export interface PluginUseRule {
  id: string
  name: string
  app: string
}

export interface PluginUseChannel {
  id: string
  name: string
  enabled: boolean
  rules: PluginUseRule[]
  deploy_apps: string[]
  routes: string[]
  on_call: string[]
  device_login: boolean
}

export interface PluginUseServer {
  id: string
  name: string
  status: string
  node_id: string
  confirmed_at: string
}

// Matches internal/pluginuses' Report.
export interface PluginUses {
  plugin: string
  kind: string
  channels: PluginUseChannel[]
  inline_rules: PluginUseRule[]
  dns_provider: boolean
  servers: PluginUseServer[]
  panels: string[]
  not_checked: string[]
  in_use: boolean
  fingerprint: string
}

export type PluginStopAction = 'disable' | 'remove'

const plugin = (name: string) => `/api/v1/plugins/${encodeURIComponent(name)}`

async function request(
  method: string,
  path: string,
  signal?: AbortSignal,
): Promise<Response> {
  const res = await fetch(path, {
    method,
    cache: 'no-store',
    signal: methodSignal(method, signal),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${method} ${path} failed: ${res.status}`),
    )
  }
  return res
}

export function usePluginUses(name: string, enabled = true) {
  return useQuery({
    enabled,
    queryKey: ['plugin-uses', name],
    queryFn: async ({ signal }) =>
      (await (
        await request(
          'GET',
          `/api/v1/plugin-uses/${encodeURIComponent(name)}`,
          signal,
        )
      ).json()) as PluginUses,
    staleTime: 0,
    gcTime: 0,
    retry: false,
  })
}

// confirm_uses makes the server refuse when the list changed since it was shown.
export function useStopPlugin(name: string, action: PluginStopAction) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (fingerprint: string) => {
      const query = `?confirm_uses=${encodeURIComponent(fingerprint)}`
      await (action === 'remove'
        ? request('DELETE', `${plugin(name)}${query}`)
        : request('POST', `${plugin(name)}/disable${query}`))
    },
    invalidate: [pluginKeys.all],
    invalidateOnError: [pluginKeys.all],
  })
}

// ref: 13c2b5876c77
