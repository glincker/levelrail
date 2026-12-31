// Network gear the operator added (internal/api/network_devices.go).
import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export const DEVICE_KINDS = [
  'router',
  'switch',
  'access_point',
  'iot',
  'other',
] as const

export type DeviceKind = (typeof DEVICE_KINDS)[number]

export interface NetworkDevice {
  id: string
  name: string
  address: string
  kind: DeviceKind
  admin_url?: string
  status: 'unknown' | 'online' | 'offline'
  last_checked_at?: string
  last_online_at?: string
  // Reported by the device and unverified.
  cert_expires_at?: string
  cert_subject?: string
  cert_issuer?: string
  cert_fingerprint?: string
  cert_status?: 'expired' | 'expiring_soon'
}

export type NetworkDeviceInput = Pick<
  NetworkDevice,
  'name' | 'address' | 'kind' | 'admin_url'
>

interface NetworkDeviceList {
  devices: NetworkDevice[] | null
  check_interval_seconds: number
}

const KEY = ['network-devices'] as const
const BASE = '/api/v1/network-devices'
const options = { fallbackMessage: 'network devices' }

export const networkDeviceListQueryOptions = () =>
  queryOptions({
    queryKey: KEY,
    queryFn: ({ signal }) =>
      apiRequest<NetworkDeviceList>(BASE, { ...options, signal }),
    // Follow the server's check interval so the page never polls faster than results change.
    refetchInterval: (query) => {
      const seconds = query.state.data?.check_interval_seconds
      return seconds ? seconds * 1000 : false
    },
  })

export function useNetworkDevices() {
  return useQuery(networkDeviceListQueryOptions())
}

export function useSaveNetworkDevice(id?: string) {
  return useApiMutation<NetworkDevice, NetworkDeviceInput>({
    fn: (body) =>
      apiRequest<NetworkDevice>(
        id ? `${BASE}/${encodeURIComponent(id)}` : BASE,
        { ...options, method: id ? 'PUT' : 'POST', body },
      ),
    invalidate: [KEY],
  })
}

export function useDeleteNetworkDevice() {
  return useApiMutation<null, string>({
    fn: (id) =>
      apiRequest<null>(`${BASE}/${encodeURIComponent(id)}`, {
        ...options,
        method: 'DELETE',
      }),
    invalidate: [KEY],
  })
}
