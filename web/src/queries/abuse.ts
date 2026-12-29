// Query-key factory and fetchers for the per-app ingress abuse defense
// (internal/api/app_abuse.go): the policy, a status condition and a dry run
// that replays recent traffic against a draft.

import {
  keepPreviousData,
  skipToken,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import type { AbuseDryRun, AbusePolicy, AppAbuse } from '../types/abuse'
import { appKeys } from './apps'
import { pollMs } from '@/lib/pollTier'

const REFETCH_MS = pollMs('active')

export const abuseKeys = {
  policy: (app: string) => [...appKeys.detail(app), 'abuse'] as const,
  dryRun: (app: string, draft: string) =>
    [...appKeys.detail(app), 'abuse-dry-run', draft] as const,
}

function path(app: string): string {
  return `/api/v1/apps/${encodeURIComponent(app)}/abuse`
}

export async function fetchAbuse(
  app: string,
  signal?: AbortSignal,
): Promise<AppAbuse> {
  return apiRequest<AppAbuse>(path(app), {
    fallbackMessage: 'fetch abuse defense failed',
    signal,
  })
}

export async function saveAbuse(
  app: string,
  policy: AbusePolicy,
): Promise<AppAbuse> {
  return apiRequest<AppAbuse>(path(app), {
    method: 'PUT',
    body: policy,
    fallbackMessage: 'save abuse defense failed',
  })
}

export async function fetchAbuseDryRun(
  app: string,
  policy: AbusePolicy,
): Promise<AbuseDryRun> {
  return apiRequest<AbuseDryRun>(`${path(app)}/dry-run`, {
    method: 'POST',
    body: { policy },
    fallbackMessage: 'abuse defense preview failed',
  })
}

export function useAppAbuse(app: string) {
  return useQuery({
    queryKey: abuseKeys.policy(app),
    queryFn: ({ signal }) => fetchAbuse(app, signal),
    refetchInterval: REFETCH_MS,
  })
}

/** useAbuseDryRun replays recent traffic against the draft; null skips the call. */
export function useAbuseDryRun(app: string, draft: AbusePolicy | null) {
  const key = draft ? JSON.stringify(draft) : ''
  return useQuery({
    queryKey: abuseKeys.dryRun(app, key),
    queryFn: draft ? () => fetchAbuseDryRun(app, draft) : skipToken,
    placeholderData: keepPreviousData,
    staleTime: 0,
    retry: false,
  })
}

export function useSaveAbuse(app: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (policy: AbusePolicy) => saveAbuse(app, policy),
    onSuccess: (data) => {
      qc.setQueryData(abuseKeys.policy(app), data)
    },
  })
}
