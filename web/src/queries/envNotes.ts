import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

export type EnvNotes = Record<string, string>

const notesPath = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/env/notes`

export const envNoteKeys = {
  list: (app: string) => ['envNotes', app] as const,
}

export function useEnvNotes(app: string) {
  return useQuery({
    queryKey: envNoteKeys.list(app),
    queryFn: async (): Promise<EnvNotes> => {
      const res = await fetch(notesPath(app))
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `load notes failed: ${res.status}`),
        )
      }
      return ((await res.json()) as { notes?: EnvNotes }).notes ?? {}
    },
  })
}

// An empty note removes it.
export function useSaveEnvNote(app: string) {
  return useApiMutation({
    fn: async ({ key, note }: { key: string; note: string }) => {
      const res = await fetch(`${notesPath(app)}/${encodeURIComponent(key)}`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ note }),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `save note failed: ${res.status}`),
        )
      }
    },
    invalidate: [envNoteKeys.list(app)],
  })
}
