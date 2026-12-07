// Signed notification links: inspect, then redeem, then the normal rollback or silence call
// (internal/api/action_links.go). The link only proves the message came from this install.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import { postJson } from './deployControl'
import { useApiMutation } from './useApiMutation'

export type ActionLinkAction = 'rollback' | 'mute'

export interface ActionLink {
  action: ActionLinkAction
  app: string
  ref: string
  expires_at: string
  /** Release a rollback link returns to; absent for mute or when nothing can be rolled back. */
  target_deploy_id?: string
  target_image?: string
}

/** Reads app and action from the unsigned payload only to pick the route; the server verifies the signature. */
export function peekActionLink(
  token: string,
): { action: ActionLinkAction; app: string } | null {
  try {
    const raw = (token.split('.')[0] ?? '')
      .replace(/-/g, '+')
      .replace(/_/g, '/')
    const data = JSON.parse(atob(raw)) as { a?: string; app?: string }
    if ((data.a === 'rollback' || data.a === 'mute') && data.app) {
      return { action: data.a, app: data.app }
    }
  } catch {
    return null
  }
  return null
}

const base = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/action-links`

export function actionLinkQueryOptions(app: string, token: string) {
  return queryOptions({
    queryKey: [...appKeys.detail(app), 'action-link', token] as const,
    retry: false,
    queryFn: async () => {
      const res = await fetch(`${base(app)}/inspect`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ token }),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `link check failed: ${res.status}`),
        )
      }
      return (await res.json()) as ActionLink
    },
  })
}

export function useActionLink(app: string, token: string) {
  return useQuery(actionLinkQueryOptions(app, token))
}

export interface ConfirmActionInput {
  action: ActionLinkAction
  token: string
  reason?: string
}

export function useConfirmActionLink(app: string) {
  return useApiMutation<unknown, ConfirmActionInput>({
    fn: async (input) => {
      const link = await postJson<ActionLink>(
        `${base(app)}/${input.action}/redeem`,
        { token: input.token },
        'redeem link',
      )
      const appPath = `/api/v1/apps/${encodeURIComponent(app)}`
      if (input.action === 'rollback') {
        return postJson(
          `${appPath}/deploys/${encodeURIComponent(link.target_deploy_id ?? '')}/rollback`,
          { confirm: true },
          'roll back deploy',
        )
      }
      return postJson(
        `${appPath}/alerts/${encodeURIComponent(link.ref)}/silence`,
        { duration: '1h', reason: input.reason ?? '' },
        'mute alert',
      )
    },
    invalidate: () => [appKeys.detail(app)],
  })
}

// ref: bd5c4e104d34
