import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  DeployGate,
  DeploySafety,
  DeploySafetyOverrides,
  RollbackTarget,
} from '../types/deployGate'
import { appKeys } from './apps'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

// Polls a release while its gate or post-deploy watch can still change.
const GATE_POLL_MS = 3000

export const deployGateKeys = {
  gate: (appName: string, deployId: string) =>
    [...appKeys.detail(appName), 'deploy-gate', deployId] as const,
  safety: (appName: string) =>
    [...appKeys.detail(appName), 'deploy-safety'] as const,
  targets: (appName: string) =>
    [...appKeys.detail(appName), 'rollback-targets'] as const,
}

async function getJson<T>(
  url: string,
  what: string,
  signal?: AbortSignal,
): Promise<T> {
  return apiRequest<T>(url, { fallbackMessage: `${what} failed`, signal })
}

function appPath(appName: string) {
  return `/api/v1/apps/${encodeURIComponent(appName)}`
}

export function deployGateQueryOptions(appName: string, deployId: string) {
  return queryOptions({
    queryKey: deployGateKeys.gate(appName, deployId),
    queryFn: ({ signal }) =>
      getJson<DeployGate>(
        `${appPath(appName)}/deploys/${encodeURIComponent(deployId)}/gate`,
        'fetch deploy gate',
        signal,
      ),
    refetchInterval: (query) =>
      query.state.data?.terminal ? false : GATE_POLL_MS,
  })
}

export function useDeployGate(appName: string, deployId: string) {
  return useQuery(deployGateQueryOptions(appName, deployId))
}

export function deploySafetyQueryOptions(appName: string) {
  return queryOptions({
    queryKey: deployGateKeys.safety(appName),
    queryFn: ({ signal }) =>
      getJson<DeploySafety>(
        `${appPath(appName)}/deploy-safety`,
        'fetch deploy safety settings',
        signal,
      ),
  })
}

export function useDeploySafety(appName: string) {
  return useQuery(deploySafetyQueryOptions(appName))
}

export function useSetDeploySafety(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<DeploySafety, ApiError, DeploySafetyOverrides>({
    mutationFn: async (overrides) => {
      return apiRequest<DeploySafety>(`${appPath(appName)}/deploy-safety`, {
        method: 'PUT',
        body: overrides,
        fallbackMessage: 'save deploy safety settings failed',
      })
    },
    onSuccess: (result) => {
      queryClient.setQueryData(deployGateKeys.safety(appName), result)
    },
  })
}

export function rollbackTargetsQueryOptions(appName: string) {
  return queryOptions({
    queryKey: deployGateKeys.targets(appName),
    queryFn: async ({ signal }) =>
      (
        await getJson<{ targets: RollbackTarget[] }>(
          `${appPath(appName)}/rollback-targets`,
          'fetch rollback targets',
          signal,
        )
      ).targets,
  })
}

export function useRollbackTargets(appName: string) {
  return useQuery(rollbackTargetsQueryOptions(appName))
}

export function useStopWatch(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<unknown, ApiError, void>({
    mutationFn: async () => {
      return apiRequest<unknown>(`${appPath(appName)}/watch/stop`, {
        method: 'POST',
        fallbackMessage: 'stop watch failed',
      })
    },
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: appKeys.detail(appName) }),
  })
}
