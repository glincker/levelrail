import { ApiError, readErrorMessage } from '../lib/apiError'
import { useInvalidatingMutation } from '../lib/useInvalidatingMutation'
import { databaseViewerKeys } from './databaseViewer'

export type RedisWriteInput =
  | { action: 'delete' | 'persist'; key: string }
  | { action: 'expire'; key: string; ttl_seconds: number }
  | { action: 'set'; key: string; value: string; expected: string }

export function useRedisWrite(name: string) {
  return useInvalidatingMutation({
    meta: { errorToast: false },
    mutationFn: async (input: RedisWriteInput) => {
      const res = await fetch(
        `/api/v1/databases/${encodeURIComponent(name)}/redis/write`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ ...input, confirm: name }),
        },
      )
      if (!res.ok) {
        throw new ApiError(res.status, await readErrorMessage(res, 'key write'))
      }
    },
    // A deleted key must not be read again: that would only answer 404.
    invalidate: (_data, input) =>
      input.action === 'delete'
        ? [[...databaseViewerKeys.all(name), 'keys']]
        : [
            [...databaseViewerKeys.all(name), 'keys'],
            databaseViewerKeys.key(name, input.key),
          ],
  })
}
