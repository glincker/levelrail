// Query-key factory and fetcher for GET /api/v1/apps/{name}/deploy-attempts
// (internal/api/deploy_attempts.go's handleListDeployAttempts): real,
// row-per-attempt deploy history, newest first. Kept in its own module,
// separate from queries/deploys.ts, for the same reason that file's own
// doc comment gives for GET /apps/{name}/deploys: the two backend
// endpoints are genuinely different resources (current reconcile status
// vs. a history log) even though both nest under the same app name, and
// queries/deploys.ts's own doc comment is explicit that nothing there
// should be shaped to imply an attempt-by-attempt log, this module is
// that log.

import { queryOptions, useSuspenseQuery } from '@tanstack/react-query'
import type { DeployAttempt } from '../types/deployAttempt'
import { appKeys } from './apps'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

export const deployAttemptKeys = {
  list: (appName: string) =>
    [...appKeys.detail(appName), 'deploy-attempts'] as const,
}

// The server returns the newest page; X-Next-Cursor leads to older rows.
const nextCursors = new Map<string, string | null>()

/** Cursor for the page after the one fetchDeployAttempts last returned, if any. */
export function olderDeployAttemptsCursor(appName: string): string | null {
  return nextCursors.get(appName) ?? null
}

export interface DeployAttemptPage {
  attempts: DeployAttempt[]
  next: string | null
}

export async function fetchDeployAttemptsPage(
  appName: string,
  cursor?: string,
  signal?: AbortSignal,
): Promise<DeployAttemptPage> {
  const q = cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/deploy-attempts${q}`,
    { signal: readSignal(signal) },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch deploy attempts failed: ${res.status}`,
      ),
    )
  }
  const body = (await res.json()) as DeployAttempt[] | null
  return {
    attempts: body ?? [],
    next: res.headers.get('X-Next-Cursor'),
  }
}

export async function fetchDeployAttempts(
  appName: string,
  signal?: AbortSignal,
): Promise<DeployAttempt[]> {
  const page = await fetchDeployAttemptsPage(appName, undefined, signal)
  nextCursors.set(appName, page.next)
  return page.attempts
}

// Polls while the app's latest attempt is still 'running' (newest-first,
// so attempts[0]), so the deploy-in-progress banner and the stage
// timeline pick up a build finishing or a rollback landing without the
// operator needing to navigate away and back. Off (false) once nothing
// is running: matches queries/activity.ts's own refetchInterval
// precedent, just conditional instead of constant.
const RUNNING_ATTEMPT_POLL_INTERVAL_MS = 3_000
// A deploy that waits for its server can take hours, so it is checked less often.
const NODE_WAIT_POLL_INTERVAL_MS = 30_000

function attemptPollInterval(attempts: DeployAttempt[]): number | false {
  if (attempts.some((a) => a.status === 'running' || a.status === 'queued')) {
    return RUNNING_ATTEMPT_POLL_INTERVAL_MS
  }
  return attempts.some((a) => a.waiting_for_node)
    ? NODE_WAIT_POLL_INTERVAL_MS
    : false
}

export function deployAttemptsQueryOptions(appName: string) {
  return queryOptions({
    queryKey: deployAttemptKeys.list(appName),
    queryFn: ({ signal }) => fetchDeployAttempts(appName, signal),
    refetchInterval: (query) => attemptPollInterval(query.state.data ?? []),
  })
}

export function useDeployAttempts(appName: string) {
  return useSuspenseQuery(deployAttemptsQueryOptions(appName))
}
