// Files an app keeps only inside its container. Never suspense and never
// retried: the pages these sit on must not wait for or depend on them.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export type UnsavedStatus =
  'found' | 'none' | 'incomplete' | 'set_aside' | 'not_checked'
export type KeepRunState =
  'running' | 'done' | 'failed' | 'kept_not_ready' | 'stopped' | 'given_up'

export type UnsavedFolder = {
  path: string
  reason: string
  files: number
  bytes: number
  at_least: boolean
  last_write?: string
  blocked?: string
}

export type KeepFolder = {
  path: string
  volume: string
  reason: string
  files: number
  bytes: number
  at_least: boolean
}

export type KeepRun = {
  id: string
  state: KeepRunState
  step: string
  message?: string
  folders: KeepFolder[] | null
  started_at: string
  finished_at?: string
}

export type UnsavedData = {
  app: string
  status: UnsavedStatus
  code?: string
  reason?: string
  checked_at?: string
  bytes: number
  at_least: boolean
  folders: UnsavedFolder[] | null
  blocked: UnsavedFolder[] | null
  other_files: number
  /** Left out files that are no cache, log or temporary file. */
  aside_files?: number
  aside_in?: string[] | null
  unchecked: number
  can_keep: boolean
  refused_code?: string
  refused?: string
  run?: KeepRun
  /** Confirms starting without the files. Only set when nothing else can end the hold. */
  give_up_hash?: string
}

export type KeepPlan = {
  app: string
  image: string
  container: string
  folders: KeepFolder[]
  volumes_now: { name: string; path: string }[] | null
  lost: UnsavedFolder[] | null
  other_files: number
  pending_changes: number
  pending_keys?: string[] | null
  need_bytes: number
  free_bytes: number
  notes: { code: string; message: string }[] | null
  declare: { file: string; text: string }[] | null
}

export type UnsavedFleetItem = {
  app: string
  status: UnsavedStatus
  code?: string
  folders: number
  bytes: number
  at_least: boolean
}

export type UnsavedFleet = {
  items: UnsavedFleetItem[] | null
  checking: boolean
}

export type KeepPlanResult = { plan: KeepPlan; plan_hash: string }

/** The folders to keep. An empty list means every folder found. */
export type KeepChoice = {
  folders: { path: string; volume: string }[]
  leaveOthers: boolean
}

const RUN_POLL_MS = 2000

export const unsavedDataKeys = {
  app: (app: string) => ['unsavedData', app] as const,
  // Outside app(), so a finished check does not throw a shown plan away.
  plan: (app: string, choice: KeepChoice) =>
    ['unsavedDataPlan', app, choice] as const,
}

const basePath = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/unsaved-data`

export function fetchUnsavedData(
  app: string,
  refresh = false,
  signal?: AbortSignal,
): Promise<UnsavedData> {
  return apiRequest<UnsavedData>(
    `${basePath(app)}${refresh ? '?refresh=true' : ''}`,
    { fallbackMessage: `failed to check the files of ${app}`, signal },
  )
}

export function useUnsavedData(app: string) {
  return useQuery({
    queryKey: unsavedDataKeys.app(app),
    queryFn: ({ signal }) => fetchUnsavedData(app, undefined, signal),
    retry: false,
    refetchInterval: (query) =>
      query.state.data?.run?.state === 'running' ? RUN_POLL_MS : false,
  })
}

const FLEET_POLL_MS = 5000

/** Every app the caller can read, from the server's last background check. */
export function useUnsavedFleet() {
  return useQuery({
    queryKey: ['unsavedDataFleet'] as const,
    queryFn: ({ signal }) =>
      apiRequest<UnsavedFleet>('/api/v1/storage/unsaved-data', {
        fallbackMessage: 'failed to list the files at risk',
        signal,
      }),
    retry: false,
    refetchInterval: (query) =>
      query.state.data?.checking ? FLEET_POLL_MS : false,
  })
}

export function keepPlanQueryOptions(app: string, choice: KeepChoice) {
  const params = new URLSearchParams()
  for (const f of choice.folders) {
    params.append('path', f.path)
    params.append('volume', f.volume)
  }
  if (choice.leaveOthers) params.set('leave_others', 'true')
  const query = params.toString()
  return queryOptions({
    queryKey: unsavedDataKeys.plan(app, choice),
    queryFn: ({ signal }) =>
      apiRequest<KeepPlanResult>(
        `${basePath(app)}/plan${query ? `?${query}` : ''}`,
        { fallbackMessage: 'failed to read the plan', signal },
      ),
    retry: false,
    gcTime: 0,
    staleTime: Infinity,
  })
}

/** Starts the copy the hash confirms. No plan finishes a run that left the app stopped. */
export function useKeepFiles(app: string) {
  return useApiMutation<{ run: KeepRun }, KeepPlanResult | null>({
    fn: (shown) =>
      apiRequest<{ run: KeepRun }>(`${basePath(app)}/keep`, {
        method: 'POST',
        body: shown
          ? {
              plan_hash: shown.plan_hash,
              folders: shown.plan.folders.map((f) => ({
                path: f.path,
                volume: f.volume,
              })),
              leave_others: (shown.plan.lost ?? []).length > 0,
            }
          : { plan_hash: '' },
        fallbackMessage: 'failed to keep the files',
      }),
    invalidate: [unsavedDataKeys.app(app)],
    // The dialog and the card show the error where the button is.
    meta: { errorToast: false },
  })
}

/** Starts a held app without its files, with the hash that was shown. */
export function useGiveUpFiles(app: string) {
  return useApiMutation<{ run: KeepRun }, string>({
    fn: (hash) =>
      apiRequest<{ run: KeepRun }>(`${basePath(app)}/keep`, {
        method: 'POST',
        body: { give_up: true, plan_hash: hash },
        fallbackMessage: 'failed to start the app',
      }),
    invalidate: [unsavedDataKeys.app(app)],
    meta: { errorToast: false },
  })
}

// ref: 2a31dd51469a
