import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { methodSignal } from '../lib/apiRequest'

export type DeviceConfigKind = 'opnsense' | 'mikrotik' | 'openwrt'

export interface DeviceConfigSource {
  id: string
  name: string
  kind: DeviceConfigKind
  address: string
  username?: string
  fingerprint?: string
  last_run_at?: string
  last_error?: string
  change_unread: boolean
}

export interface DeviceConfigVersion {
  id: string
  size_bytes: number
  created_at: string
}

export interface DeviceConfigLine {
  op: '+' | '-'
  text: string
}

export interface NewDeviceConfig {
  name: string
  kind: DeviceConfigKind
  address: string
  username: string
  credential: string
  fingerprint: string
}

const BASE = '/api/v1/device-configs'
const keys = {
  all: ['device-configs'] as const,
  versions: (id: string) => ['device-configs', id, 'versions'] as const,
}

export const deviceConfigPath = (id: string) =>
  `${BASE}/${encodeURIComponent(id)}`

async function call(
  path: string,
  method = 'GET',
  body?: unknown,
  signal?: AbortSignal,
) {
  const res = await fetch(path, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
    signal: methodSignal(method, signal),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${res.status}`),
    )
  }
  return res
}

export function useDeviceConfigs() {
  return useQuery({
    queryKey: keys.all,
    queryFn: async ({ signal }) =>
      (await (
        await call(BASE, undefined, undefined, signal)
      ).json()) as DeviceConfigSource[],
    retry: false,
  })
}

export function useDeviceConfigVersions(id: string) {
  return useQuery({
    queryKey: keys.versions(id),
    queryFn: async ({ signal }) =>
      (await (
        await call(
          `${deviceConfigPath(id)}/versions`,
          undefined,
          undefined,
          signal,
        )
      ).json()) as DeviceConfigVersion[],
  })
}

export function useDeviceConfigDiff(id: string, version: string | null) {
  return useQuery({
    queryKey: ['device-configs', id, 'diff', version],
    enabled: version !== null,
    gcTime: 0,
    queryFn: async ({ signal }) =>
      (await (
        await call(
          `${deviceConfigPath(id)}/versions/${encodeURIComponent(version ?? '')}/diff`,
          undefined,
          undefined,
          signal,
        )
      ).json()) as DeviceConfigLine[],
  })
}

function useInvalidating<V, R>(fn: (v: V) => Promise<R>) {
  return useApiMutation({
    fn,
    invalidate: [keys.all],
    invalidateOnError: [keys.all],
  })
}

export const useAddDeviceConfig = () =>
  useInvalidating((req: NewDeviceConfig) => call(BASE, 'POST', req))

export const useUpdateDeviceConfig = () =>
  useInvalidating(({ id, req }: { id: string; req: NewDeviceConfig }) =>
    call(deviceConfigPath(id), 'PUT', req),
  )

export const useRunDeviceConfig = () =>
  useInvalidating(
    async (id: string) =>
      (await (await call(`${deviceConfigPath(id)}/run`, 'POST')).json()) as {
        changed: boolean
      },
  )

export const useAckDeviceConfig = () =>
  useInvalidating((id: string) => call(`${deviceConfigPath(id)}/ack`, 'POST'))

export const useDeleteDeviceConfig = () =>
  useInvalidating(({ id, confirm }: { id: string; confirm: string }) =>
    call(deviceConfigPath(id), 'DELETE', { confirm }),
  )

// ref: e3d9518d2b44
