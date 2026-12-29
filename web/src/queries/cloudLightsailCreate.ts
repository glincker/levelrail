import { useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { apiRequest } from '../lib/apiRequest'
import { cloudAccountKeys } from './cloudAccounts'

export interface LightsailRegion {
  name: string
  display_name: string
  zones: string[] | null
}

export interface LightsailBundle {
  id: string
  name: string
  price_usd: number
  cpus: number
  ram_gb: number
  disk_gb: number
  allowed: boolean
}

export interface LightsailBlueprint {
  id: string
  name: string
  version: string
}

export interface LightsailCreateInput {
  region: string
  name: string
  availability_zone: string
  blueprint_id: string
  bundle_id: string
}

const base = (id: string) =>
  `/api/v1/cloud-accounts/${encodeURIComponent(id)}/aws/lightsail`
const key = (id: string) =>
  [...cloudAccountKeys.all, 'aws', id, 'lightsail'] as const

function useList<T>(
  id: string,
  resource: 'regions' | 'bundles' | 'blueprints',
  region: string,
  enabled: boolean,
) {
  return useQuery({
    queryKey: [...key(id), resource, region],
    retry: false,
    enabled,
    queryFn: async ({ signal }) => {
      const query = region ? `?region=${encodeURIComponent(region)}` : ''
      const res = await apiRequest<Record<string, T[] | null>>(
        `${base(id)}/${resource}${query}`,
        { fallbackMessage: `load ${resource} failed`, signal },
      )
      return res[resource] ?? []
    },
  })
}

export const useLightsailRegions = (id: string, enabled: boolean) =>
  useList<LightsailRegion>(id, 'regions', '', enabled)
export const useLightsailBundles = (id: string, region: string) =>
  useList<LightsailBundle>(id, 'bundles', region, region !== '')
export const useLightsailBlueprints = (id: string, region: string) =>
  useList<LightsailBlueprint>(id, 'blueprints', region, region !== '')

export function useCreateLightsailInstance(id: string) {
  return useApiMutation({
    meta: { errorToast: false },
    // Creating costs money, so a failed request is never sent again by itself
    // (mutations do not retry unless told to).
    fn: (body: LightsailCreateInput) =>
      apiRequest<unknown>(`${base(id)}/instances`, {
        method: 'POST',
        body,
        fallbackMessage: 'server create failed',
      }),
    invalidate: [key(id)],
    invalidateOnError: [key(id)],
  })
}

// ref: 7bdf1cc14080
