// /api/v1/apps/{name}/scheduled-deploys (internal/api/scheduled_deploys.go):
// one-shot image, git ref or promotion deploys that run once at a set time.

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from '@/components/ui/toast'
import { appKeys } from './apps'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { randomId } from '../lib/randomId'

export type ScheduledDeployStatus =
  | 'pending'
  | 'running'
  | 'fired'
  | 'pending_approval'
  | 'skipped_freeze'
  | 'missed'
  | 'canceled'
  | 'failed'

export interface ScheduledDeploy {
  id: string
  service_name: string
  kind: 'image' | 'git' | 'promote'
  image?: string
  ref?: string
  run_at: string
  status: ScheduledDeployStatus
  reason?: string
  approval_id?: string
  created_by?: string
  created_at: string
  updated_at?: string
  finished_at?: string
  // Set for a promotion; source_app is absent when the viewer cannot read that app.
  source_app?: string
  environment_id?: string
  release_id?: string
  include_env?: boolean
  batch_id?: string
  /** Set on a save whose image the registry could not confirm. */
  warning?: string
}

export interface ScheduledDeployInput {
  run_at: string
  image?: string
  ref?: string
}

export type ScheduledDeployChanges = Partial<ScheduledDeployInput> & {
  // The version being edited; the server refuses the edit if the row moved on.
  updated_at?: string
}

export const scheduledDeployKeys = {
  list: (appName: string) =>
    [...appKeys.detail(appName), 'scheduled-deploys'] as const,
}

function baseURL(appName: string) {
  return `/api/v1/apps/${encodeURIComponent(appName)}/scheduled-deploys`
}

async function fail(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export function useScheduledDeploys(appName: string, enabled = true) {
  return useQuery({
    queryKey: scheduledDeployKeys.list(appName),
    queryFn: async ({ signal }): Promise<ScheduledDeploy[]> => {
      return (
        (await apiRequest<ScheduledDeploy[] | null>(baseURL(appName), {
          fallbackMessage: 'fetch scheduled deploys failed',
          signal,
        })) ?? []
      )
    },
    enabled,
    retry: false,
  })
}

function useScheduleImageWarning() {
  const { t } = useTranslation('appRows')
  return ({ warning }: ScheduledDeploy) => {
    if (!warning) return
    toast.add({
      title: t('imageUnverified'),
      description: warning,
      type: 'warning',
    })
  }
}

export function useCreateScheduledDeploy(appName: string) {
  const warnImage = useScheduleImageWarning()
  const queryClient = useQueryClient()
  return useMutation<ScheduledDeploy, ApiError, ScheduledDeployInput>({
    mutationFn: async (input) => {
      const res = await fetch(baseURL(appName), {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'Idempotency-Key': randomId(),
        },
        body: JSON.stringify(input),
      })
      if (!res.ok) return fail(res, 'schedule deploy')
      return (await res.json()) as ScheduledDeploy
    },
    onSuccess: (saved) => {
      warnImage(saved)
      return queryClient.invalidateQueries({
        queryKey: scheduledDeployKeys.list(appName),
      })
    },
  })
}

export function useUpdateScheduledDeploy(appName: string) {
  const warnImage = useScheduleImageWarning()
  const queryClient = useQueryClient()
  return useMutation<
    ScheduledDeploy,
    ApiError,
    { id: string; changes: ScheduledDeployChanges }
  >({
    mutationFn: async ({ id, changes }) => {
      return apiRequest<ScheduledDeploy>(
        `${baseURL(appName)}/${encodeURIComponent(id)}`,
        {
          method: 'PATCH',
          body: changes,
          fallbackMessage: 'edit scheduled deploy failed',
        },
      )
    },
    onSuccess: warnImage,
    // A 409 means the row already ran, so refresh on failure too.
    onSettled: () =>
      queryClient.invalidateQueries({
        queryKey: scheduledDeployKeys.list(appName),
      }),
  })
}

export function useCancelScheduledDeploy(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<ScheduledDeploy, ApiError, string>({
    mutationFn: async (id) => {
      return apiRequest<ScheduledDeploy>(
        `${baseURL(appName)}/${encodeURIComponent(id)}`,
        { method: 'DELETE', fallbackMessage: 'cancel scheduled deploy failed' },
      )
    },
    onSuccess: () =>
      queryClient.invalidateQueries({
        queryKey: scheduledDeployKeys.list(appName),
      }),
  })
}
