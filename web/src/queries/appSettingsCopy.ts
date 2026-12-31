// POST /api/v1/apps/{name}/settings/copy (internal/api/app_settings_copy.go): preview, then apply.

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'

export const COPY_SECTIONS = [
  'rollout',
  'auto_rollback',
  'slo_rollback',
  'deploy_safety',
  'cancel_superseded',
  'health_check',
  'restart_schedule',
] as const

// Not ticked until asked for: a wrong check fails a deploy, a schedule restarts apps.
export const OPT_IN_SECTIONS: readonly string[] = [
  'health_check',
  'restart_schedule',
]

export type CopySection = (typeof COPY_SECTIONS)[number]

export type CopyStatus =
  | 'same'
  | 'would_copy'
  | 'copied'
  | 'changed'
  | 'source_empty'
  | 'invalid'
  | 'protected'
  | 'denied'
  | 'not_found'
  | 'failed'

export interface CopyRow {
  app: string
  // Missing when the row is about the whole app.
  section?: CopySection
  status: CopyStatus
  // Empty when the app uses the instance default.
  before: string
  after: string
  message?: string
}

export interface CopySettingsResponse {
  from: string
  dry_run: boolean
  sections: { section: CopySection; value: string; set: boolean }[]
  results: CopyRow[]
  counts: Partial<Record<CopyStatus, number>>
  warnings: { code: string; count: number; message: string }[]
}

export interface CopySettingsChoice {
  from: string
  names: string[]
  sections: CopySection[]
  resetEmpty: boolean
  spreadMinutes: number
}

// Without expected rows this is a dry run.
function postSettingsCopy(
  choice: CopySettingsChoice,
  expected?: CopyRow[],
  signal?: AbortSignal,
): Promise<CopySettingsResponse> {
  return apiRequest<CopySettingsResponse>(
    `/api/v1/apps/${encodeURIComponent(choice.from)}/settings/copy`,
    {
      method: 'POST',
      body: {
        to: { names: choice.names },
        sections: choice.sections,
        reset_empty: choice.resetEmpty,
        spread_minutes: choice.spreadMinutes,
        dry_run: expected === undefined,
        expected,
      },
      fallbackMessage: 'copy settings failed',
      signal,
    },
  )
}

export function useSettingsCopyPlan(choice: CopySettingsChoice) {
  return useQuery({
    queryKey: ['app-settings-copy-plan', choice] as const,
    queryFn: ({ signal }) => postSettingsCopy(choice, undefined, signal),
    enabled: choice.from !== '' && choice.sections.length > 0,
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  })
}

export function useApplySettingsCopy() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: ({
      choice,
      expected,
    }: {
      choice: CopySettingsChoice
      expected: CopyRow[]
    }) => postSettingsCopy(choice, expected),
    invalidate: [appKeys.all],
  })
}

// ref: deeed0bde376
