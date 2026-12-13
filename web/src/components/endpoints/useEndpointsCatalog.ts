import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../../lib/apiError'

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
      const res = await fetch('/api/v1/system/endpoints')
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `fetch endpoints failed: ${res.status}`),
        )
      }
      const body = (await res.json()) as { endpoints?: SystemEndpoint[] }
      return body.endpoints ?? []
    },
  })
}

// ref: c83577da3e42
