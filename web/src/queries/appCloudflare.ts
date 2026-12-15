// Matches GET /api/v1/apps/{id}/cloudflare; hidden zones are left out by the server.

import { useQuery } from '@tanstack/react-query'
import { cfRequest } from './cloudflareApi'

export interface AppCfRecord {
  id: string
  type: string
  content: string
  proxied: boolean
}

export interface AppCfHostname {
  hostname: string
  zone_id: string
  zone_name: string
  proxied: boolean
  records: AppCfRecord[]
  tunnel: { id: string; name: string; status: string } | null
  cache: { development_mode: boolean; last_purge_at: string | null } | null
  access_app: { id: string; name: string } | null
  cert: { kind: 'edge' | 'origin'; expires_at: string; warn: boolean } | null
}

export interface AppCloudflare {
  connected: boolean
  hostnames: AppCfHostname[]
  sources: { cloudflare: string }
}

export const appCloudflareKey = (id: string) =>
  ['apps', id, 'cloudflare'] as const

export function useAppCloudflare(id: string) {
  return useQuery({
    queryKey: appCloudflareKey(id),
    queryFn: ({ signal }) =>
      cfRequest<AppCloudflare>(
        `/api/v1/apps/${encodeURIComponent(id)}/cloudflare`,
        { signal, fallbackMessage: 'Could not load the Cloudflare links' },
      ),
    retry: false,
  })
}

// ref: fff834072f90
