// Init step and sidecar state (on the app resource) and their logs.
import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { AppHelper } from '../types/appHelpers'
import { appDetailQueryOptions, appKeys } from './apps'

const POLL_MS = Number(import.meta.env.VITE_APP_CONTAINERS_POLL_MS) || 5000
const LOG_LINES = Number(import.meta.env.VITE_APP_HELPER_LOG_LINES) || 500

export function helperKey(h: Pick<AppHelper, 'kind' | 'name' | 'replica'>) {
  return `${h.kind}:${h.name}:${h.replica}`
}

export function useAppHelpers(name: string) {
  return useQuery({
    ...appDetailQueryOptions(name),
    refetchInterval: (query) =>
      query.state.data?.helpers?.length ? POLL_MS : false,
  })
}

export interface HelperLogLine {
  timestamp: string
  stream: string
  message: string
}

export function helperLogsQueryOptions(name: string, helper: AppHelper) {
  return queryOptions({
    queryKey: [...appKeys.detail(name), 'helper-logs', helperKey(helper)],
    queryFn: async (): Promise<HelperLogLine[]> => {
      const params = new URLSearchParams({
        [helper.kind]: helper.name,
        replica: String(helper.replica),
        limit: String(LOG_LINES),
      })
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(name)}/logs?${params.toString()}`,
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `fetch helper logs failed: ${res.status}`,
          ),
        )
      }
      const body = (await res.json()) as { entries: HelperLogLine[] }
      return body.entries
    },
    refetchInterval: helper.state === 'running' ? POLL_MS : false,
  })
}

// ref: 7936b1f30eb2
