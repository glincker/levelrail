// Query for the search over an app's deploy logs (internal/api/deploy_log_search.go).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface DeployLogMatch {
  deploy_id: string
  started_at: string
  line: number
  text: string
}

export interface DeployLogSearchResult {
  searched: number
  truncated: boolean
  matches: DeployLogMatch[]
}

export function useDeployLogSearch(app: string, query: string) {
  return useQuery({
    queryKey: ['deploy-log-search', app, query],
    enabled: query.length >= 2,
    queryFn: ({ signal }) =>
      apiRequest<DeployLogSearchResult>(
        `/api/v1/apps/${encodeURIComponent(app)}/deploy-log-search?q=${encodeURIComponent(query)}`,
        { fallbackMessage: 'deploy log search failed', signal },
      ),
  })
}
