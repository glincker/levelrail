import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface PreviewIdleReport {
  idle_sleep_minutes: number
  previews: { pr_number: number; asleep: boolean; freed_bytes: number }[]
  asleep: number
  freed_bytes: number
  memory_gib_hours_7d: number | null
}

export function usePreviewIdleReport(appName: string) {
  return useQuery({
    queryKey: ['preview-idle', appName],
    queryFn: async ({ signal }): Promise<PreviewIdleReport> => {
      return apiRequest<PreviewIdleReport>(
        `/api/v1/apps/${encodeURIComponent(appName)}/previews/idle`,
        { fallbackMessage: 'fetch preview idle', signal },
      )
    },
  })
}

// ref: d05e1773d1f4
