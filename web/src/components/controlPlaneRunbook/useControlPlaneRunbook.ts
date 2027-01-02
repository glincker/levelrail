import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../../lib/apiRequest'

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
      return apiRequest<ControlPlaneRunbook>('/api/v1/control-plane/runbook', {
        fallbackMessage: 'fetch runbook failed',
      })
    },
  })
}

// ref: 16f8db3d6a03
