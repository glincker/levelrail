// If-Match contract of the plain shared env GET/PUT
// (internal/api/shared_env_revision.go): a stale save gets 409 env_changed.

import i18n from 'i18next'
import type { QueryClient, QueryKey } from '@tanstack/react-query'
import { toast, toastAction } from '@/components/ui/toast'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

export const ENV_CHANGED = 'env_changed'

// Last ETag seen per env path, so a save names the values it was based on.
const revisions = new Map<string, string>()

// The ETag an unsaved draft started from, so a background refetch cannot move it.
const drafts = new Map<string, string>()

export function holdEnvRevision(path: string, held: boolean) {
  const tag = revisions.get(path)
  if (!held) drafts.delete(path)
  else if (tag && !drafts.has(path)) drafts.set(path, tag)
}

function remember(path: string, res: Response) {
  const tag = res.headers.get('ETag')
  if (tag) revisions.set(path, tag)
  else revisions.delete(path)
}

export function isEnvChanged(error: unknown): boolean {
  return error instanceof ApiError && error.code === ENV_CHANGED
}

export async function getPlainEnv(
  path: string,
  fallback: string,
  signal?: AbortSignal,
): Promise<Record<string, string>> {
  const res = await fetch(path, { signal: readSignal(signal) })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${fallback}: ${res.status}`),
    )
  }
  remember(path, res)
  return (await res.json()) as Record<string, string>
}

export async function putPlainEnv(
  path: string,
  vars: Record<string, string>,
  fallback: string,
  query = '',
): Promise<Record<string, string>> {
  const match = drafts.get(path) ?? revisions.get(path)
  const res = await fetch(`${path}${query}`, {
    method: 'PUT',
    headers: {
      'Content-Type': 'application/json',
      ...(match ? { 'If-Match': match } : {}),
    },
    body: JSON.stringify(vars),
  })
  if (!res.ok) {
    const error = new ApiError(
      res.status,
      await readErrorMessage(res, `${fallback}: ${res.status}`),
    )
    if (!isEnvChanged(error)) throw error
    // The user is now told, so a reload may move the draft onto the new values.
    drafts.delete(path)
    throw new ApiError(res.status, i18n.t('envEditor:sharedChanged.message'), {
      code: ENV_CHANGED,
    })
  }
  drafts.delete(path)
  remember(path, res)
  return (await res.json()) as Record<string, string>
}

// The typed text stays in the form; reloading is the user's choice.
export function offerEnvReload(
  error: unknown,
  queryClient: QueryClient,
  queryKey: QueryKey,
) {
  if (!isEnvChanged(error)) return
  toast.add({
    type: 'error',
    title: i18n.t('envEditor:sharedChanged.message'),
    actionProps: toastAction(i18n.t('envEditor:sharedChanged.reload'), () => {
      void queryClient.invalidateQueries({ queryKey })
    }),
  })
}
