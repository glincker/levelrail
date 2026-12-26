// Init step and sidecar state (on the app resource) and their logs.
import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { AppHelper, AppHelpersConfig } from '../types/appHelpers'
import { appDetailQueryOptions, appKeys } from './apps'
import { useApiMutation } from './useApiMutation'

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

function helpersConfigUrl(name: string) {
  return `/api/v1/apps/${encodeURIComponent(name)}/helpers`
}

async function readHelpersConfig(res: Response): Promise<AppHelpersConfig> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `helpers request failed: ${res.status}`),
    )
  }
  return (await res.json()) as AppHelpersConfig
}

export function useAppHelpersConfig(name: string) {
  return useQuery({
    queryKey: [...appKeys.detail(name), 'helpers-config'],
    queryFn: async () => readHelpersConfig(await fetch(helpersConfigUrl(name))),
    gcTime: 0,
  })
}

export function useSaveAppHelpers(name: string) {
  return useApiMutation({
    fn: async (config: AppHelpersConfig) =>
      readHelpersConfig(
        await fetch(helpersConfigUrl(name), {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(config),
        }),
      ),
    invalidate: [appKeys.detail(name)],
    invalidateOnError: [appKeys.detail(name)],
  })
}

// ref: 7936b1f30eb2
