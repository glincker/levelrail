import { queryOptions } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { appKeys } from './apps'

export interface PagesLogLine {
  step?: string
  stream: string
  line: string
  at?: string
}

export interface PagesDeployLog {
  deploy_id: string
  status: string
  running: boolean
  lines: PagesLogLine[]
}

/** Seeds the poll gap while a build runs; the server snapshot is cheap. */
const RUNNING_POLL_MS = 2000

export function pagesDeployLogQueryOptions(
  name: string,
  deployId: string,
  tail = 0,
) {
  return queryOptions({
    queryKey: [...appKeys.detail(name), 'pages-deploy-log', deployId, tail],
    queryFn: async ({ signal }): Promise<PagesDeployLog> => {
      const qs = tail > 0 ? `?tail=${tail}` : ''
      return apiRequest<PagesDeployLog>(
        `/api/v1/static-sites/${encodeURIComponent(name)}/deploys/${encodeURIComponent(deployId)}/log${qs}`,
        { fallbackMessage: 'deploy log failed', signal },
      )
    },
    refetchInterval: (q) => (q.state.data?.running ? RUNNING_POLL_MS : false),
  })
}
