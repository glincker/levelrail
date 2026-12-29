// Matches internal/api/app_timetravel*.go: composed app state at a moment.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { appKeys } from './apps'
import { timelineKeys } from './appTimeline'
import {
  configRevisionKeys,
  type ConfigFieldChange,
  type RevertResult,
} from './appConfigRevisions'
import { useApiMutation } from './useApiMutation'

export interface TimeTravelDeploy {
  id: string
  image: string
  image_digest?: string
  commit_sha?: string
  source?: string
  started_at: string
}

export interface TimeTravelState {
  app: string
  at: string
  revision: { n: number; at: string; actor: string }
  deploy?: TimeTravelDeploy
  env_keys: string[] | null
  secret_refs: string[] | null
  domains: string[] | null
  replicas: number
  strategy?: string
}

export interface TimeTravelDiff {
  app: string
  from: string
  to: string
  from_revision: number
  to_revision: number
  changes: ConfigFieldChange[] | null
}

export const timeTravelKeys = {
  at: (app: string, t: string) =>
    [...appKeys.detail(app), 'time-travel', 'at', t] as const,
  diff: (app: string, from: string, to: string) =>
    [...appKeys.detail(app), 'time-travel', 'diff', from, to] as const,
}

const base = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}`

export function useAppStateAt(app: string, t: string) {
  return useQuery({
    queryKey: timeTravelKeys.at(app, t),
    queryFn: ({ signal }) =>
      apiRequest<TimeTravelState>(
        `${base(app)}/at?t=${encodeURIComponent(t)}`,
        {
          fallbackMessage: 'fetch app state failed',
          signal,
        },
      ),
    placeholderData: keepPreviousData,
    retry: false,
  })
}

export function useAppDiff(app: string, from: string, to: string) {
  return useQuery({
    queryKey: timeTravelKeys.diff(app, from, to),
    queryFn: ({ signal }) =>
      apiRequest<TimeTravelDiff>(
        `${base(app)}/diff?from=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}`,
        { fallbackMessage: 'fetch app diff failed', signal },
      ),
    placeholderData: keepPreviousData,
    retry: false,
  })
}

export function useRevertToTime(app: string) {
  return useApiMutation<RevertResult, { t: string; dryRun: boolean }>({
    fn: ({ t, dryRun }) =>
      apiRequest<RevertResult>(
        `${base(app)}/at/revert?t=${encodeURIComponent(t)}&dry_run=${dryRun ? 'true' : 'false'}`,
        { method: 'POST', fallbackMessage: 'revert to time failed' },
      ),
    invalidate: (vars) =>
      vars.dryRun
        ? []
        : [
            configRevisionKeys.list(app),
            appKeys.detail(app),
            timelineKeys.list(app),
          ],
    meta: { errorToast: false },
  })
}

// ref: 95e056004db6
