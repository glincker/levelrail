import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

// Matches internal/api's appDevicesResource.
export interface AppDevice {
  path: string
  class: 'serial' | 'video' | 'gpu-render'
  granted_by: string
  created_at: string
  active: boolean
  reason?: string
  still_attached?: boolean
}

export interface AppDevices {
  app: string
  devices: AppDevice[]
  supported: boolean
}

const key = (app: string) => ['app-devices', app] as const
const path = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}/devices`

export function useAppDevices(app: string) {
  return useQuery({
    queryKey: key(app),
    queryFn: ({ signal }) =>
      apiRequest<AppDevices>(path(app), {
        signal,
        fallbackMessage: 'fetch devices failed',
      }),
  })
}

export function useGrantAppDevice(app: string) {
  return useApiMutation({
    fn: (device: string) =>
      apiRequest<AppDevices>(path(app), {
        method: 'PUT',
        body: { path: device },
        fallbackMessage: 'grant device failed',
      }),
    invalidate: [key(app)],
  })
}

export function useRevokeAppDevice(app: string) {
  return useApiMutation({
    fn: (device: string) =>
      apiRequest<AppDevices>(
        `${path(app)}?path=${encodeURIComponent(device)}`,
        { method: 'DELETE', fallbackMessage: 'revoke device failed' },
      ),
    invalidate: [key(app)],
  })
}

// ref: 97143527c646
