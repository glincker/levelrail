import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface PushPreferences {
  muted_projects: string[]
  min_severity: '' | 'warning' | 'critical'
  muted_events?: string[]
}

const URL_PATH = '/api/v1/me/preferences/push'
const KEY = ['push-preferences']

async function read(res: Response): Promise<PushPreferences> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `push preferences failed: ${res.status}`),
    )
  }
  return (await res.json()) as PushPreferences
}

export function usePushPreferences() {
  return useQuery({
    queryKey: KEY,
    queryFn: async ({ signal }) =>
      read(await fetch(URL_PATH, { signal: readSignal(signal) })),
    retry: false,
  })
}

export function useSavePushPreferences() {
  const client = useQueryClient()
  return useApiMutation({
    fn: async (prefs: PushPreferences) =>
      read(
        await fetch(URL_PATH, {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(prefs),
        }),
      ),
    invalidate: [],
    onSuccess: (data) => {
      client.setQueryData(KEY, data)
    },
  })
}

// ref: c74f9573c4c3
