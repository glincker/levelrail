import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface SnmpReport {
  configured: boolean
  error?: string
  name?: string
  uptime_seconds: number
  interfaces: { name: string; up: boolean }[]
  supplies: { name: string; percent: number; warn: boolean }[]
  temperatures: { celsius: number; warn: boolean }[]
}

export interface SnmpSettings {
  version: '2c' | '3'
  username: string
  auth_protocol: string
  priv_protocol: string
  secret: string
  priv_secret: string
}

const path = (id: string) =>
  `/api/v1/network-devices/${encodeURIComponent(id)}/snmp`

export function useDeviceSnmp(id: string) {
  return useQuery({
    queryKey: ['device-snmp', id],
    queryFn: ({ signal }) =>
      apiRequest<SnmpReport>(path(id), {
        signal,
        fallbackMessage: 'read SNMP failed',
      }),
    retry: false,
    staleTime: 60_000,
  })
}

export interface SnmpSample {
  at: string
  supply_percent: number
  temp_celsius: number
}

export function useDeviceSnmpHistory(id: string, enabled: boolean) {
  return useQuery({
    queryKey: ['device-snmp', id, 'history'],
    queryFn: ({ signal }) =>
      apiRequest<SnmpSample[]>(`${path(id)}/history`, {
        signal,
        fallbackMessage: 'read SNMP history failed',
      }),
    enabled,
    retry: false,
    staleTime: 60_000,
  })
}

export function useSaveDeviceSnmp(id: string) {
  return useApiMutation({
    fn: (body: SnmpSettings) =>
      apiRequest<void>(path(id), {
        method: 'PUT',
        body,
        fallbackMessage: 'save SNMP settings failed',
      }),
    invalidate: [['device-snmp', id]],
  })
}

// ref: 1f91cfbec0f7
