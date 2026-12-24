import { queryOptions, useQuery, useQueryClient } from '@tanstack/react-query'
import type {
  DeploySmoke,
  SmokeChecks,
  SmokeChecksRequest,
  SmokeManualRun,
} from '../types/deploySmoke'
import { appKeys } from './apps'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

// Polls a deploy while its checks have no verdict yet.
const PENDING_POLL_MS = 5000

export const deploySmokeKeys = {
  checks: (appName: string) =>
    [...appKeys.detail(appName), 'smoke-checks'] as const,
  results: (appName: string) =>
    [...appKeys.detail(appName), 'deploy-smoke'] as const,
  result: (appName: string, deployId: string) =>
    [...deploySmokeKeys.results(appName), deployId] as const,
}

async function requestJson<T>(
  url: string,
  what: string,
  init?: RequestInit,
): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

function appPath(appName: string) {
  return `/api/v1/apps/${encodeURIComponent(appName)}`
}

export function smokeChecksQueryOptions(appName: string) {
  return queryOptions({
    queryKey: deploySmokeKeys.checks(appName),
    queryFn: () =>
      requestJson<SmokeChecks>(
        `${appPath(appName)}/smoke-checks`,
        'fetch smoke checks',
      ),
  })
}

export function useSmokeChecks(appName: string) {
  return useQuery(smokeChecksQueryOptions(appName))
}

export function deploySmokeQueryOptions(appName: string, deployId: string) {
  return queryOptions({
    queryKey: deploySmokeKeys.result(appName, deployId),
    queryFn: () =>
      requestJson<DeploySmoke>(
        `${appPath(appName)}/deploys/${encodeURIComponent(deployId)}/smoke`,
        'fetch smoke results',
      ),
    refetchInterval: (query) =>
      query.state.data?.state === 'pending' ? PENDING_POLL_MS : false,
  })
}

export function useDeploySmoke(appName: string, deployId: string) {
  return useQuery(deploySmokeQueryOptions(appName, deployId))
}

export function useSetSmokeChecks(appName: string) {
  const queryClient = useQueryClient()
  return useApiMutation<SmokeChecks, SmokeChecksRequest>({
    fn: (body) =>
      requestJson<SmokeChecks>(
        `${appPath(appName)}/smoke-checks`,
        'save smoke checks',
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        },
      ),
    invalidate: [deploySmokeKeys.results(appName)],
    onSuccess: (saved) => {
      queryClient.setQueryData(deploySmokeKeys.checks(appName), saved)
    },
  })
}

export function useRunSmokeChecks(appName: string) {
  return useApiMutation<SmokeManualRun>({
    fn: () =>
      requestJson<SmokeManualRun>(
        `${appPath(appName)}/smoke-checks/run`,
        'run smoke checks',
        { method: 'POST' },
      ),
    invalidate: [deploySmokeKeys.results(appName)],
  })
}
