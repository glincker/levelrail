import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface CrontabPreviewJob {
  line: number
  name: string
  schedule: string
  next_run: string
  command: string
  check_path?: boolean
  user?: string
  exists?: boolean
}

export interface CrontabPreviewSkip {
  line: number
  code: string
  ref_line?: number
}

export interface CrontabPreview {
  timezone: string
  jobs: CrontabPreviewJob[]
  skipped: CrontabPreviewSkip[]
  env_names: string[]
}

export interface CrontabPreviewInput {
  crontab: string
  timezone: string
  system: boolean
}

// A mutation, not a query: the pasted text may hold passwords and must not be cached.
export function useCrontabPreview(appName: string) {
  return useApiMutation({
    gcTime: 0,
    invalidate: [],
    fn: (input: CrontabPreviewInput) =>
      apiRequest<CrontabPreview>(
        `/api/v1/apps/${encodeURIComponent(appName)}/jobs/import-preview`,
        {
          method: 'POST',
          body: input,
          fallbackMessage: 'preview crontab failed',
        },
      ),
  })
}

// ref: b363012edaf0
