import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pluginKeys, type Plugin } from './plugins'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export type PluginWithSettings = Plugin & { needs_settings?: string[] }

export type PluginFieldType =
  'string' | 'number' | 'integer' | 'boolean' | 'enum' | 'json'

export interface PluginConfigField {
  name: string
  type: PluginFieldType
  description?: string
  enum?: string[]
  required: boolean
  secret: boolean
}

export interface PluginConfig {
  plugin: string
  config: Record<string, unknown>
  secret_set: string[]
  schema: PluginConfigField[]
  schema_available: boolean
  needs_settings: string[]
  values_hidden?: boolean
  revision: string
}

export interface PluginConfigResult extends PluginConfig {
  changed: string[]
  added_hosts: string[]
  removed_hosts: string[]
  restarted: boolean
}

export interface PluginConfigUpdate {
  config: Record<string, unknown>
  confirm_hosts?: string[]
  revision: string
}

export class PluginHostsError extends ApiError {
  readonly hosts: string[]

  constructor(message: string, hosts: string[]) {
    super(409, message)
    this.name = 'PluginHostsError'
    this.hosts = hosts
  }
}

const url = (name: string) =>
  `/api/v1/plugin-config/${encodeURIComponent(name)}`

async function fail(res: Response): Promise<never> {
  const body = (await res
    .clone()
    .json()
    .catch(() => null)) as { code?: string; added_hosts?: string[] } | null
  const message = await readErrorMessage(
    res,
    `${url('')} failed: ${res.status}`,
  )
  if (body?.code === 'confirm_hosts' && body.added_hosts?.length) {
    throw new PluginHostsError(message, body.added_hosts)
  }
  throw new ApiError(res.status, message)
}

export function usePluginConfig(name: string) {
  return useQuery({
    queryKey: ['plugin-config', name],
    queryFn: async ({ signal }) => {
      const res = await fetch(url(name), {
        cache: 'no-store',
        signal: readSignal(signal),
      })
      if (!res.ok) await fail(res)
      return (await res.json()) as PluginConfig
    },
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  })
}

export function useSavePluginConfig(name: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (update: PluginConfigUpdate) => {
      const res = await fetch(url(name), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(update),
      })
      if (!res.ok) await fail(res)
      return (await res.json()) as PluginConfigResult
    },
    invalidate: [pluginKeys.all, ['plugin-config', name]],
    invalidateOnError: [pluginKeys.all, ['plugin-config', name]],
  })
}

// ref: 05d3e9fa3161
