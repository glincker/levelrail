import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../../lib/apiRequest'

// Matches systemEndpoint in internal/api/system_endpoints.go.
export interface SystemEndpoint {
  name: string
  method: string
  path: string
  url: string
  auth: string
  use: string
}

export function useEndpointsCatalog() {
  return useQuery({
    queryKey: ['system-endpoints'],
    retry: false,
    queryFn: async (): Promise<SystemEndpoint[]> => {
      const body = await apiRequest<{ endpoints?: SystemEndpoint[] }>(
        '/api/v1/system/endpoints',
        { fallbackMessage: 'fetch endpoints failed' },
      )
      return body.endpoints ?? []
    },
  })
}

// ref: c83577da3e42
