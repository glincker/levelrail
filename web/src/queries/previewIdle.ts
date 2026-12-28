import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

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
    queryFn: async (): Promise<PreviewIdleReport> => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(appName)}/previews/idle`,
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `fetch preview idle: ${res.status}`),
        )
      }
      return (await res.json()) as PreviewIdleReport
    },
  })
}

// ref: d05e1773d1f4
