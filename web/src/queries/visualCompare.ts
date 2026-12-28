// Fetcher for GET /api/v1/apps/{name}/deploys/visual-compare
// (internal/api/deploy_visual_compare.go). Not suspending: pictures are
// optional and must never hold up the rest of the compare page.

import { useQuery } from '@tanstack/react-query'
import { appKeys } from './apps'
import { apiRequest } from '../lib/apiRequest'

export interface VisualCompareArea {
  x: number
  y: number
  width: number
  height: number
}

export interface VisualCompareSide {
  deploy_id?: string
  image_url?: string
  path?: string
  source?: string
  reason?: string
  width?: number
  height?: number
  captured_at?: string
}

export interface VisualCompare {
  state: 'ok' | 'no_picture' | 'not_comparable'
  from: VisualCompareSide
  to: VisualCompareSide
  changed: boolean
  changed_percent: number
  min_change_percent: number
  /** Fractions of the picture, 0 to 1. */
  areas: VisualCompareArea[]
}

async function fetchVisualCompare(
  appName: string,
  from: string,
  to: string | undefined,
  signal?: AbortSignal,
): Promise<VisualCompare> {
  const params = new URLSearchParams({ from })
  if (to) params.set('to', to)
  return apiRequest<VisualCompare>(
    `/api/v1/apps/${encodeURIComponent(appName)}/deploys/visual-compare?${params.toString()}`,
    { fallbackMessage: 'fetch picture comparison failed', signal },
  )
}

export function useVisualCompare(
  appName: string,
  from: string,
  to: string | undefined,
) {
  return useQuery({
    queryKey: [
      ...appKeys.detail(appName),
      'deploys',
      'visual-compare',
      from,
      to ?? 'current',
    ] as const,
    queryFn: ({ signal }) => fetchVisualCompare(appName, from, to, signal),
    retry: false,
  })
}
