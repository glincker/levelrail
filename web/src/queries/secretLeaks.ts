// Queries for /api/v1/apps/{name}/secret-leaks: names, counts and times, never a value.

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface SecretLeak {
  id: string
  app: string
  kind: 'secret' | 'shape'
  name: string
  count: number
  first_seen: string
  last_seen: string
}

export const secretLeaksKey = (app: string) =>
  ['apps', app, 'secret-leaks'] as const

const base = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/secret-leaks`

export function useSecretLeaks(app: string) {
  return useQuery({
    queryKey: secretLeaksKey(app),
    queryFn: async ({ signal }) => {
      const res = await fetch(base(app), { signal: readSignal(signal) })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `load secret findings: ${res.status}`),
        )
      }
      return (await res.json()) as SecretLeak[]
    },
    staleTime: 60_000,
  })
}

export function useDismissSecretLeak(app: string) {
  return useApiMutation<void, string>({
    invalidate: [[...secretLeaksKey(app)]],
    fn: async (id) => {
      const res = await fetch(
        `${base(app)}/${encodeURIComponent(id)}/dismiss`,
        { method: 'POST' },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `dismiss finding: ${res.status}`),
        )
      }
    },
  })
}

// ref: a36257a6c205
