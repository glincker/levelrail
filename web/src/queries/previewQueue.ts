import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface PreviewQueueEntry {
  pr_number: number
  position: number
  branch: string
}

export function usePreviewQueue(appName: string) {
  return useQuery({
    queryKey: ['preview-queue', appName],
    queryFn: async (): Promise<PreviewQueueEntry[]> => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(appName)}/previews/queue`,
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `fetch preview queue: ${res.status}`),
        )
      }
      return ((await res.json()) as PreviewQueueEntry[] | null) ?? []
    },
    // Only a queue with someone in it can change on its own.
    refetchInterval: (query) => (query.state.data?.length ? 10_000 : false),
  })
}

// ref: cdcd0f22ae88
