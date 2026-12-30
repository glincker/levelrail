import { ApiError, readErrorMessage } from '../lib/apiError'
import { throwIfHeld } from '../lib/heldAction'
import { appKeys } from './apps'
import type { ComposeDeployResponse } from './compose'
import { composeKeys } from './composeStack'
import { useApiMutation } from './useApiMutation'

export interface ComposeEditInput {
  compose: string
  baseRevision: number
  profiles?: string[]
}

export function composeEditUrl(appId: string, input: ComposeEditInput) {
  const query = new URLSearchParams({
    base_revision: String(input.baseRevision),
  })
  if (input.profiles?.length) query.set('profiles', input.profiles.join(','))
  return `/api/v1/apps/${encodeURIComponent(appId)}/compose?${query.toString()}`
}

export function useEditCompose(appId: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (input: ComposeEditInput) => {
      const res = await fetch(composeEditUrl(appId, input), {
        method: 'POST',
        headers: { 'Content-Type': 'text/yaml' },
        body: input.compose,
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, 'deploy failed'),
        )
      }
      const body = (await res.json()) as ComposeDeployResponse
      throwIfHeld(res.status, body)
      return body
    },
    invalidate: [composeKeys.all, appKeys.all],
    invalidateOnError: [composeKeys.all, appKeys.all],
  })
}

// ref: 7f95260c2d8d
