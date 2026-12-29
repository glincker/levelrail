import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import { envHealthKeys } from './envHealth'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface EnvRevision {
  rev: number
  at: string
  actor: string
  names: string[]
}

export interface EnvRevisionDiff {
  added: string[]
  removed: string[]
  changed: string[]
  unreadable?: boolean
  changed_hidden?: boolean
}

export const envRevisionKeys = {
  list: (app: string) => ['envRevisions', app] as const,
  diff: (app: string, from: number, to: number) =>
    ['envRevisions', app, 'diff', from, to] as const,
}

const base = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/env/revisions`

async function readJSON<T>(res: Response, fallback: string): Promise<T> {
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res, fallback))
  }
  return (await res.json()) as T
}

export function useEnvRevisions(app: string) {
  return useQuery({
    queryKey: envRevisionKeys.list(app),
    retry: false,
    queryFn: async ({ signal }): Promise<EnvRevision[]> => {
      const body = await readJSON<{ revisions: EnvRevision[] }>(
        await fetch(base(app), { signal: readSignal(signal) }),
        'load env revisions failed',
      )
      return body.revisions
    },
  })
}

// from is the latest revision and to the target, so "added" is what a restore adds.
export function useEnvRevisionDiff(
  app: string,
  from: number,
  to: number | null,
) {
  return useQuery({
    queryKey: envRevisionKeys.diff(app, from, to ?? 0),
    enabled: to !== null,
    queryFn: async ({ signal }) =>
      readJSON<EnvRevisionDiff>(
        await fetch(
          `${base(app)}/diff?from=${String(from)}&to=${String(to ?? 0)}`,
          { signal: readSignal(signal) },
        ),
        'compare env revisions failed',
      ),
  })
}

export function useRestoreEnvRevision(app: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (rev: number) =>
      readJSON<{ revision: number }>(
        await fetch(`${base(app)}/${String(rev)}/restore`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ confirm: app }),
        }),
        'restore env revision failed',
      ),
    invalidate: [
      envRevisionKeys.list(app),
      envHealthKeys.check(app),
      envHealthKeys.history(app),
      appKeys.all,
    ],
  })
}

// ref: 5279d7f4b1b4
