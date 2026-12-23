import { queryOptions, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export type CanvasViewMapMode = 'edit' | 'locked' | 'wall'
export type CanvasViewUsageMode =
  'off' | 'cpu' | 'memory' | 'cost' | 'errors' | 'backups'

export interface CanvasViewCamera {
  x: number
  y: number
  zoom: number
}

export interface CanvasView {
  id: string
  name: string
  camera: CanvasViewCamera
  layers: string[]
  show_empty: boolean | null
  map_mode?: CanvasViewMapMode
  usage_mode?: CanvasViewUsageMode
  updated_at: string
}

export interface CanvasViewsResource {
  views: CanvasView[]
  hash: string
}

export interface CanvasViewInput {
  name: string
  camera: CanvasViewCamera
  layers: string[]
  show_empty: boolean | null
  map_mode: CanvasViewMapMode
  usage_mode: CanvasViewUsageMode
}

export const canvasViewsKeys = {
  list: (projectId: string) => ['canvas-views', projectId] as const,
}

const base = (projectId: string) =>
  `/api/v1/projects/${encodeURIComponent(projectId)}/canvas-views`

// Views are personal and only change from this user's own tabs, so no polling.
export function canvasViewsQueryOptions(projectId: string) {
  return queryOptions({
    queryKey: canvasViewsKeys.list(projectId),
    queryFn: ({ signal }) =>
      apiRequest<CanvasViewsResource>(base(projectId), {
        signal,
        fallbackMessage: 'load saved views',
      }),
    enabled: projectId !== '',
  })
}

// Every write carries the last seen hash, so a stale tab gets a 409 instead of overwriting.
export function useCanvasViewMutations(projectId: string, baseHash: string) {
  const qc = useQueryClient()
  const keys = [canvasViewsKeys.list(projectId)]
  // A 409 means another tab changed the list, so refetch to get the new hash.
  const stale = () => {
    void qc.invalidateQueries({ queryKey: keys[0] })
  }
  const create = useApiMutation({
    fn: (input: CanvasViewInput) =>
      apiRequest<CanvasView>(base(projectId), {
        method: 'POST',
        body: { ...input, base_hash: baseHash },
        fallbackMessage: 'save view',
      }),
    invalidate: keys,
    onError: stale,
  })
  const rename = useApiMutation({
    fn: (v: { id: string; name: string }) =>
      apiRequest<CanvasView>(`${base(projectId)}/${encodeURIComponent(v.id)}`, {
        method: 'PATCH',
        body: { name: v.name, base_hash: baseHash },
        fallbackMessage: 'rename view',
      }),
    invalidate: keys,
    onError: stale,
  })
  const remove = useApiMutation({
    fn: (id: string) =>
      apiRequest<null>(`${base(projectId)}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'delete view',
      }),
    invalidate: keys,
    onError: stale,
  })
  return { create, rename, remove }
}

// ref: 50b0a9460e0a
