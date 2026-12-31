import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { DraftOp } from '../lib/canvasDraft'
import {
  clearDraft,
  isOp,
  migrateLocalDraft,
  saveDraft,
  type ServerCanvasDraft,
  type StoredDraft,
} from '../lib/canvasDraftStorage'
import type { CanvasPositions } from '../lib/infraCanvasLayout'
import { useApiMutation } from './useApiMutation'

const endpoint = (projectId: string) =>
  `/api/v1/projects/${encodeURIComponent(projectId)}/canvas-draft`

export const canvasDraftKeys = {
  all: ['canvasDraft'] as const,
  project: (projectId: string) => [...canvasDraftKeys.all, projectId] as const,
}

export interface SaveCanvasDraftVars {
  projectId: string
  draft: StoredDraft
  // Hash of the draft this edit started from; a mismatch is refused with 409.
  baseHash?: string
}

function parseDraft(body: unknown): ServerCanvasDraft {
  const b = (typeof body === 'object' && body !== null ? body : {}) as Record<
    string,
    unknown
  >
  const ops: DraftOp[] = Array.isArray(b.ops) ? b.ops.filter(isOp) : []
  const placements =
    typeof b.placements === 'object' && b.placements !== null
      ? (b.placements as CanvasPositions)
      : {}
  return {
    ops,
    placements,
    ...(typeof b.note === 'string' && b.note !== '' ? { note: b.note } : {}),
    hash: typeof b.hash === 'string' ? b.hash : '',
  }
}

async function readDraft(res: Response, what: string) {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
  return parseDraft(await res.json())
}

export async function putCanvasDraft(
  vars: SaveCanvasDraftVars,
): Promise<ServerCanvasDraft> {
  // Local first so an offline or failed save never loses the edit.
  saveDraft(vars.projectId, vars.draft)
  const res = await fetch(endpoint(vars.projectId), {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      ops: vars.draft.ops,
      placements: vars.draft.placements,
      ...(vars.draft.note ? { note: vars.draft.note } : {}),
      ...(vars.baseHash ? { base_hash: vars.baseHash } : {}),
    }),
  })
  return readDraft(res, 'save canvas draft')
}

export async function deleteCanvasDraft(
  projectId: string,
): Promise<ServerCanvasDraft> {
  const res = await fetch(endpoint(projectId), { method: 'DELETE' })
  const out = await readDraft(res, 'discard canvas draft')
  clearDraft(projectId)
  return out
}

export async function fetchCanvasDraft(
  projectId: string,
  signal?: AbortSignal,
): Promise<ServerCanvasDraft> {
  const res = await fetch(endpoint(projectId), { cache: 'no-store', signal })
  const server = await readDraft(res, 'load canvas draft')
  const out = await migrateLocalDraft(projectId, server, (draft) =>
    putCanvasDraft({ projectId, draft }),
  )
  // Keep the offline cache in step with what the server holds.
  if (out.hash !== '') saveDraft(projectId, out)
  return out
}

export const canvasDraftQueryOptions = (projectId: string) =>
  queryOptions({
    queryKey: canvasDraftKeys.project(projectId),
    queryFn: ({ signal }) => fetchCanvasDraft(projectId, signal),
    staleTime: 30_000,
    retry: false,
  })

export function useCanvasDraft(projectId: string) {
  return useQuery(canvasDraftQueryOptions(projectId))
}

export function useSaveCanvasDraft() {
  return useApiMutation<ServerCanvasDraft, SaveCanvasDraftVars>({
    // An emptied draft is discarded so it stops counting toward the per user cap.
    fn: (vars) =>
      vars.draft.ops.length === 0
        ? deleteCanvasDraft(vars.projectId)
        : putCanvasDraft(vars),
    invalidate: (vars) => [canvasDraftKeys.project(vars.projectId)],
  })
}

export function useDiscardCanvasDraft() {
  return useApiMutation<ServerCanvasDraft, string>({
    fn: deleteCanvasDraft,
    invalidate: (projectId) => [canvasDraftKeys.project(projectId)],
  })
}

// ref: aba001299702
