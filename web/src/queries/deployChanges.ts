import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import type {
  ApiChanges,
  ContractSide,
  PageCheck,
  SlowRoutes,
} from '../types/deployChanges'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'

// The after window is still filling, so ask again now and then.
const WAITING_POLL_MS = 60_000

export const deployChangeKeys = {
  slowRoutes: (app: string, deployId: string) =>
    [...appKeys.detail(app), 'slow-routes', deployId] as const,
  apiChanges: (app: string) => [...appKeys.detail(app), 'api-changes'] as const,
  pageChecks: (app: string) => [...appKeys.detail(app), 'page-check'] as const,
}

const appPath = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}`

export function useSlowRoutes(app: string, deployId: string) {
  return useQuery({
    queryKey: deployChangeKeys.slowRoutes(app, deployId),
    queryFn: ({ signal }) =>
      apiRequest<SlowRoutes>(
        `${appPath(app)}/deploys/${encodeURIComponent(deployId)}/slow-routes`,
        { signal, priority: 'low', fallbackMessage: 'load slow routes failed' },
      ),
    refetchInterval: (q) =>
      q.state.data?.state === 'waiting' ? WAITING_POLL_MS : false,
  })
}

export function useApiChanges(app: string, to: string, from?: string) {
  return useQuery({
    queryKey: [...deployChangeKeys.apiChanges(app), from ?? '', to],
    queryFn: ({ signal }) => {
      const search = new URLSearchParams({ to })
      if (from) search.set('from', from)
      return apiRequest<ApiChanges>(
        `${appPath(app)}/api-changes?${search.toString()}`,
        { signal, priority: 'low', fallbackMessage: 'load API changes failed' },
      )
    },
    retry: false,
  })
}

export function useCaptureApiContract(app: string) {
  return useApiMutation<ContractSide>({
    fn: () =>
      apiRequest<ContractSide>(`${appPath(app)}/api-changes/capture`, {
        method: 'POST',
        fallbackMessage: 'read API document failed',
      }),
    invalidate: [deployChangeKeys.apiChanges(app)],
  })
}

export function usePageCheck(app: string, deployId: string) {
  return useQuery({
    queryKey: [...deployChangeKeys.pageChecks(app), deployId],
    queryFn: ({ signal }) =>
      apiRequest<PageCheck>(
        `${appPath(app)}/deploys/${encodeURIComponent(deployId)}/page-check`,
        { signal, priority: 'low', fallbackMessage: 'load page check failed' },
      ),
  })
}

export function useRunPageCheck(app: string) {
  return useApiMutation<PageCheck>({
    fn: () =>
      apiRequest<PageCheck>(`${appPath(app)}/page-check/run`, {
        method: 'POST',
        fallbackMessage: 'page check failed',
      }),
    invalidate: [deployChangeKeys.pageChecks(app)],
  })
}

// ref: 81d7a267d60e
