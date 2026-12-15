import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../../lib/apiError'

// Matches drRunbookResponse in internal/api/dr_runbook.go.
export interface ControlPlaneRunbook {
  generated_at: string
  markdown: string
}

export function useControlPlaneRunbook(enabled: boolean) {
  return useQuery({
    queryKey: ['control-plane-runbook'],
    enabled,
    retry: false,
    queryFn: async (): Promise<ControlPlaneRunbook> => {
      const res = await fetch('/api/v1/control-plane/runbook')
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `fetch runbook failed: ${res.status}`),
        )
      }
      return (await res.json()) as ControlPlaneRunbook
    },
  })
}

// ref: 16f8db3d6a03
