// SNMPv3 monitoring of a NAS (internal/api/nas_snmp.go). Passwords are write only.
import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface NasSnmpHost {
  host: string
  port?: number
  username: string
  auth_protocol: string
  priv_protocol: string
}

export interface SaveNasSnmpRequest extends NasSnmpHost {
  auth_password?: string
  priv_password?: string
}

export interface NasDisk {
  name: string
  model?: string
  status: string
  health?: string
  temperature_c?: number
  level: string
}

export interface NasVolume {
  name: string
  status: string
  total_bytes: number
  free_bytes: number
  used_percent: number
  level: string
}

export interface NasHealth {
  host: string
  reachable: boolean
  message?: string
  checked_at: string
  status: string
  problems: string[]
  system: {
    model?: string
    version?: string
    temperature_c?: number
    status: string
  }
  disks: NasDisk[]
  volumes: NasVolume[]
}

export interface NasHealthSample {
  checked_at: string
  reachable: boolean
  status: string
  max_disk_temp_c?: number
  max_volume_used_percent?: number
}

export const nasKeys = {
  all: ['nas-snmp'] as const,
  hosts: () => [...nasKeys.all, 'hosts'] as const,
  health: (host: string) => [...nasKeys.all, 'health', host] as const,
  history: (host: string) => [...nasKeys.all, 'history', host] as const,
}

async function request(url: string, init?: RequestInit): Promise<Response> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `nas request failed: ${res.status}`),
    )
  }
  return res
}

export const nasHostsQueryOptions = () =>
  queryOptions({
    queryKey: nasKeys.hosts(),
    queryFn: async ({ signal }) => {
      const res = await request('/api/v1/nas/snmp', {
        signal: readSignal(signal),
      })
      return ((await res.json()) as { hosts: NasSnmpHost[] | null }).hosts ?? []
    },
  })

export function useNasHosts() {
  return useQuery(nasHostsQueryOptions())
}

// No polling: every read is live and can wake sleeping disks.
export function useNasHealth(host: string, enabled: boolean) {
  return useQuery({
    queryKey: nasKeys.health(host),
    queryFn: async ({ signal }) => {
      const res = await request(
        `/api/v1/nas/snmp/health?host=${encodeURIComponent(host)}`,
        { signal: readSignal(signal) },
      )
      return (await res.json()) as NasHealth
    },
    enabled,
    retry: false,
    refetchOnWindowFocus: false,
  })
}

// Stored readings only, so this never wakes the NAS. Newest first.
export function useNasHistory(host: string) {
  return useQuery({
    queryKey: nasKeys.history(host),
    queryFn: async ({ signal }) => {
      const res = await request(
        `/api/v1/nas/snmp/history?host=${encodeURIComponent(host)}`,
        { signal: readSignal(signal) },
      )
      return (
        ((await res.json()) as { samples: NasHealthSample[] | null }).samples ??
        []
      )
    },
    retry: false,
  })
}

export function useSaveNasSnmp() {
  return useApiMutation<NasSnmpHost, SaveNasSnmpRequest>({
    fn: async (body) => {
      const res = await request('/api/v1/nas/snmp', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      })
      return (await res.json()) as NasSnmpHost
    },
    invalidate: [nasKeys.all],
  })
}

export function useDeleteNasSnmp() {
  return useApiMutation<void, string>({
    fn: async (host) => {
      await request(`/api/v1/nas/snmp?host=${encodeURIComponent(host)}`, {
        method: 'DELETE',
      })
    },
    invalidate: [nasKeys.all],
  })
}
