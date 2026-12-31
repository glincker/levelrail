import { useQuery } from '@tanstack/react-query'
import type {
  AppTracking,
  AppTrackingLink,
  CreateTrackingConnectionRequest,
  TrackingConnection,
  TrackingConnections,
  TrackingProject,
} from '../types/trackingServers'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appIntegrationKeys } from './appIntegrations'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'

const CONNECTIONS = '/api/v1/tracking/connections'

export const trackingServerKeys = {
  connections: ['tracking-connections'] as const,
  projects: (id: string) => ['tracking-connections', id, 'projects'] as const,
  app: (appName: string) => [...appKeys.detail(appName), 'tracking'] as const,
  deploy: (appName: string, deployId: string) =>
    [...trackingServerKeys.app(appName), deployId] as const,
}

async function request(
  url: string,
  what: string,
  method = 'GET',
  body?: unknown,
  signal?: AbortSignal,
) {
  const res = await fetch(url, {
    method,
    signal,
    ...(body === undefined
      ? {}
      : {
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        }),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return res
}

async function requestJson<T>(
  url: string,
  what: string,
  method?: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  return (await (await request(url, what, method, body, signal)).json()) as T
}

function appPath(appName: string) {
  return `/api/v1/apps/${encodeURIComponent(appName)}/tracking`
}

/** Root only on the server, so callers pass enabled=false for everyone else. */
export function useTrackingConnections(enabled: boolean) {
  return useQuery({
    queryKey: trackingServerKeys.connections,
    queryFn: ({ signal }) =>
      requestJson<TrackingConnections>(
        CONNECTIONS,
        'load tracking servers',
        undefined,
        undefined,
        signal,
      ),
    enabled,
  })
}

export function useTrackingProjects(connectionId: string, enabled: boolean) {
  return useQuery({
    queryKey: trackingServerKeys.projects(connectionId),
    queryFn: async ({ signal }) => {
      const res = await requestJson<{ projects: TrackingProject[] | null }>(
        `${CONNECTIONS}/${encodeURIComponent(connectionId)}/projects`,
        'load projects',
        undefined,
        undefined,
        signal,
      )
      return res.projects ?? []
    },
    enabled,
  })
}

export function useAppTracking(appName: string) {
  return useQuery({
    queryKey: trackingServerKeys.app(appName),
    queryFn: ({ signal }) =>
      requestJson<AppTracking>(
        appPath(appName),
        'load error tracking',
        undefined,
        undefined,
        signal,
      ),
  })
}

export function useDeployTracking(appName: string, deployId: string) {
  return useQuery({
    queryKey: trackingServerKeys.deploy(appName, deployId),
    queryFn: ({ signal }) =>
      requestJson<AppTracking>(
        `${appPath(appName)}?deploy=${encodeURIComponent(deployId)}`,
        'load error tracking',
        undefined,
        undefined,
        signal,
      ),
  })
}

function useConnectionMutation<A, R>(fn: (arg: A) => Promise<R>) {
  return useApiMutation<R, A>({
    fn,
    invalidate: [trackingServerKeys.connections, appKeys.all],
    meta: { errorToast: false },
  })
}

export function useConnectTracking() {
  return useConnectionMutation((req: CreateTrackingConnectionRequest) =>
    requestJson<TrackingConnection>(CONNECTIONS, 'connect', 'POST', req),
  )
}

export function useRecheckTracking() {
  return useConnectionMutation((id: string) =>
    requestJson<TrackingConnection>(
      `${CONNECTIONS}/${encodeURIComponent(id)}/test`,
      'check',
      'POST',
    ),
  )
}

export function useDisconnectTracking() {
  return useConnectionMutation((id: string) =>
    request(`${CONNECTIONS}/${encodeURIComponent(id)}`, 'disconnect', 'DELETE'),
  )
}

function useAppTrackingMutation<A, R>(
  appName: string,
  fn: (arg: A) => Promise<R>,
) {
  return useApiMutation<R, A>({
    fn,
    invalidate: [
      trackingServerKeys.app(appName),
      appIntegrationKeys.list(appName),
      trackingServerKeys.connections,
    ],
    meta: { errorToast: false },
  })
}

export function useAttachTracking(appName: string) {
  return useAppTrackingMutation(
    appName,
    (req: { connection_id: string; project: string }) =>
      requestJson<AppTrackingLink>(appPath(appName), 'attach', 'POST', req),
  )
}

export function useDetachTracking(appName: string) {
  return useAppTrackingMutation(appName, (id: string) =>
    request(
      `${appPath(appName)}/${encodeURIComponent(id)}`,
      'detach',
      'DELETE',
    ),
  )
}

export function useTestTracking(appName: string) {
  return useAppTrackingMutation(appName, (id: string) =>
    requestJson<AppTrackingLink>(
      `${appPath(appName)}/${encodeURIComponent(id)}/test`,
      'test event',
      'POST',
    ),
  )
}

// ref: 24c0769ed20b
