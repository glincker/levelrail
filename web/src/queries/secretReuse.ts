// Queries for /api/v1/secrets/reuse: names and outcomes only, never a value.

import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import type { StepUpScope } from './envProtection'
import { sharedEnvKeys, type SharedEnvScope } from './sharedEnv'
import { useApiMutation } from './useApiMutation'

/** The server checks a comparison like a reveal, under this scope. */
export const SECRET_REUSE_STEP_UP: StepUpScope = {
  action: 'reveal',
  app: 'secrets:reuse',
}

export interface ReuseRow {
  app: string
  key: string
  status: 'planned' | 'blocked' | 'kept' | 'moved' | 'replaced' | 'failed'
  reason?: string
  needs_approval?: boolean
  /** Set for a shared secret that keeps the old value; app is empty then. */
  shared?: Pick<ReusePlace, 'kind' | 'id'>
  shared_name?: string
}

export interface ReusePlace {
  kind: Extract<SharedEnvScope, 'project' | 'environment'>
  id: string
  name: string
  key: string
  exists: boolean
  rows: ReuseRow[]
  new_apps: string[]
  blocked?: string
  blocked_by: string[]
}

export interface ReuseGroup {
  id: string
  project_id?: string
  project?: string
  keys: string[]
  app_count: number
  copies: { app: string; key: string; environment?: string }[]
  places: ReusePlace[]
}

export interface ReuseList {
  groups: ReuseGroup[]
  min_length: number
}

export interface ReuseShareResult {
  group: string
  dry_run: boolean
  plan_hash: string
  place: ReusePlace
}

export interface ReuseReplaceResult {
  group: string
  dry_run: boolean
  plan_hash: string
  rows: ReuseRow[]
}

async function post<T>(path: string, body: object): Promise<T> {
  const res = await fetch(`/api/v1/secrets/reuse${path}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as T
}

/** The card and its dialogs show the error, or ask for the password. A toast would hide behind that prompt. */
const shownInPlace = { errorToast: false }

/** A comparison is audited, so it runs on request and is never repeated in the background. */
export function useFindSecretReuse(project: string) {
  return useApiMutation({
    meta: shownInPlace,
    fn: () => post<ReuseList>('', { project }),
    invalidate: [],
  })
}

export interface ReuseShareRequest {
  group: string
  project: string
  to: Pick<ReusePlace, 'kind' | 'id'>
  key: string
  dry_run: boolean
  plan_hash?: string
  allow_new_apps?: boolean
}

export function useShareReusedSecret() {
  return useApiMutation({
    meta: shownInPlace,
    fn: (req: ReuseShareRequest) => post<ReuseShareResult>('/share', req),
    invalidate: (req) => (req.dry_run ? [] : [sharedEnvKeys.all, appKeys.all]),
    invalidateOnError: (req) =>
      req.dry_run ? [] : [sharedEnvKeys.all, appKeys.all],
  })
}

export interface ReuseReplaceRequest {
  group: string
  project: string
  dry_run: boolean
  plan_hash?: string
  value?: string
}

export function useReplaceReusedSecret() {
  return useApiMutation({
    meta: shownInPlace,
    fn: (req: ReuseReplaceRequest) => post<ReuseReplaceResult>('/replace', req),
    // The variables hold the new value, so they go away with the dialog.
    gcTime: 0,
    invalidate: (req) => (req.dry_run ? [] : [appKeys.all]),
    invalidateOnError: (req) => (req.dry_run ? [] : [appKeys.all]),
  })
}

// ref: 0d88b2c9e0a2
