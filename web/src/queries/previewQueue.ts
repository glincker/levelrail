import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface PreviewQueueEntry {
  pr_number: number
  position: number
  branch: string
}

export function usePreviewQueue(appName: string) {
  return useQuery({
    queryKey: ['preview-queue', appName],
    queryFn: async ({ signal }): Promise<PreviewQueueEntry[]> => {
      return (
        (await apiRequest<PreviewQueueEntry[] | null>(
          `/api/v1/apps/${encodeURIComponent(appName)}/previews/queue`,
          { fallbackMessage: 'fetch preview queue', signal },
        )) ?? []
      )
    },
    // Only a queue with someone in it can change on its own.
    refetchInterval: (query) => (query.state.data?.length ? 10_000 : false),
  })
}

// ref: cdcd0f22ae88
