import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import type { ConnectionBudget } from '../types/connectionBudget'

export function useConnectionBudget(
  app: string,
  replicas: number,
  enabled: boolean,
) {
  return useQuery({
    queryKey: ['connection-budget', app, replicas] as const,
    queryFn: ({ signal }) =>
      apiRequest<ConnectionBudget>(
        `/api/v1/apps/${encodeURIComponent(app)}/connection-budget?replicas=${replicas}`,
        { signal, fallbackMessage: 'connection budget failed' },
      ),
    retry: false,
    enabled,
  })
}

// ref: ae9f8d3f8043
