import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface WallboardItem {
  name: string
  state: string
}

export interface WallboardBoard {
  generated_at: string
  servers: WallboardItem[]
  apps: WallboardItem[]
  backups: WallboardItem[]
  alerts?: WallboardItem[]
}

export interface WallboardLink {
  id: string
  name: string
  expires_at: string
  token?: string
}

const key = ['wallboards'] as const
const BASE = '/api/v1/wallboards'

// The board is read without a session, with the link token as the only credential.
export function useWallboard(token: string) {
  return useQuery({
    queryKey: ['wallboard'],
    queryFn: async ({ signal }) => {
      const res = await fetch('/api/v1/hooks/wallboard', {
        signal,
        credentials: 'omit',
        headers: { 'X-Wallboard-Token': token },
      })
      if (!res.ok) throw new Error(String(res.status))
      return (await res.json()) as WallboardBoard
    },
    enabled: token !== '',
    refetchInterval: 30_000,
    retry: false,
  })
}

export function useWallboardLinks() {
  return useQuery({
    queryKey: key,
    queryFn: ({ signal }) =>
      apiRequest<{ links: WallboardLink[] }>(BASE, {
        signal,
        fallbackMessage: 'fetch wall board links failed',
      }),
    retry: false,
  })
}

export function useCreateWallboard() {
  return useApiMutation({
    fn: (body: { name: string; days: number }) =>
      apiRequest<WallboardLink>(BASE, {
        method: 'POST',
        body,
        fallbackMessage: 'create wall board link failed',
      }),
    invalidate: [key],
  })
}

export function useRevokeWallboard() {
  return useApiMutation({
    fn: (id: string) =>
      apiRequest<void>(`${BASE}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'revoke wall board link failed',
      }),
    invalidate: [key],
  })
}

// ref: fd639a516bf0
