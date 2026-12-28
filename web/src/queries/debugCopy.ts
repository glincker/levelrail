// /api/v1/apps/{name}/debug-copies: throwaway containers of an app version that wait
// instead of starting the app, so a shell can be opened in a version that will not start.
import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface DebugCopy {
  id: string
  app: string
  deploy_id?: string
  image: string
  running: boolean
  created_at: string
  expires_at: string
  original_command: string[]
}

const debugCopiesKey = (app: string) =>
  [...appKeys.detail(app), 'debug-copies'] as const

const debugCopiesUrl = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/debug-copies`

async function ensureOk(res: Response, what: string) {
  if (res.ok) return
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export function debugCopiesQueryOptions(app: string) {
  return queryOptions({
    queryKey: debugCopiesKey(app),
    queryFn: async ({ signal }) => {
      const res = await fetch(debugCopiesUrl(app), {
        signal: readSignal(signal),
      })
      await ensureOk(res, 'list debug copies')
      return (await res.json()) as DebugCopy[]
    },
    retry: false,
  })
}

export function useStartDebugCopy(app: string) {
  return useApiMutation({
    // The drawer shows the error itself.
    meta: { errorToast: false },
    fn: async ({ deployId }: { deployId?: string }) => {
      const res = await fetch(debugCopiesUrl(app), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(deployId ? { deploy_id: deployId } : {}),
      })
      await ensureOk(res, 'start debug copy')
      return (await res.json()) as DebugCopy
    },
    invalidate: [debugCopiesKey(app)],
  })
}

export function useRemoveDebugCopy(app: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (id: string) => {
      const res = await fetch(
        `${debugCopiesUrl(app)}/${encodeURIComponent(id)}`,
        { method: 'DELETE' },
      )
      await ensureOk(res, 'remove debug copy')
    },
    invalidate: [debugCopiesKey(app)],
  })
}
