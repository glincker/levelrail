import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface AdoptExportFile {
  name: string
  content: string
}

export function useAdoptExport(app: string, enabled: boolean) {
  return useQuery({
    queryKey: ['migrate', 'adopt-export', app],
    enabled,
    retry: false,
    queryFn: async ({ signal }) => {
      const res = await fetch(
        `/api/v1/migration/adopt/in-place/export?${new URLSearchParams({ app })}`,
        { signal },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, res.statusText),
        )
      }
      const body = (await res.json()) as { files: AdoptExportFile[] | null }
      return body.files ?? []
    },
  })
}

// ref: 19363d258d5b
