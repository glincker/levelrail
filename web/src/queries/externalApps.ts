// Stacks another tool runs, shown as apps (internal/api/external_apps.go). Root only.
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useIsRoot } from '../hooks/useIsRoot'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '../lib/pollTier'
import { adoptDiscoveryKey } from './adoptDiscovery'
import { containerKeys } from './containers'
import { useApiMutation } from './useApiMutation'

export type ExternalAppStatus =
  'running' | 'partial' | 'paused' | 'stopped' | 'missing'

export interface ExternalAppContainer {
  name: string
  service?: string
  image: string
  state: Exclude<ExternalAppStatus, 'partial'>
  health?: string
  ports:
    { container_port: number; host_port: number; protocol: string }[] | null
  /** Only on a single app; available is null when it could not be told. */
  update?: { available: boolean | null; checked_at: string }
}

export interface ExternalApp {
  name: string
  compose_project?: string
  project_id?: string
  status: ExternalAppStatus
  running: number
  containers: ExternalAppContainer[] | null
  claimed_at: string
}

export const externalAppsKey = ['external-apps'] as const
const BASE = '/api/v1/external-apps'
const options = { fallbackMessage: 'external apps' }
const pathOf = (name: string) => `${BASE}/${encodeURIComponent(name)}`

export function useExternalApps() {
  const isRoot = useIsRoot()
  return useQuery({
    queryKey: externalAppsKey,
    queryFn: ({ signal }) =>
      apiRequest<ExternalApp[] | null>(BASE, { ...options, signal }),
    enabled: isRoot,
    refetchInterval: pollMs('active'),
    retry: false,
  })
}

export function useExternalApp(name: string) {
  return useQuery({
    queryKey: [...externalAppsKey, name],
    queryFn: ({ signal }) =>
      apiRequest<ExternalApp>(pathOf(name), { ...options, signal }),
    refetchInterval: pollMs('active'),
    retry: false,
  })
}

export function useExternalAppLogs(name: string, container: string) {
  return useQuery({
    queryKey: [...externalAppsKey, name, 'logs', container],
    queryFn: ({ signal }) =>
      apiRequest<{ container: string; logs: string }>(
        `${pathOf(name)}/logs?${new URLSearchParams({ container }).toString()}`,
        { ...options, signal },
      ),
    enabled: container !== '',
    refetchInterval: pollMs('live'),
    retry: false,
  })
}

export function useRunExternalApp(name: string) {
  return useApiMutation<ExternalApp, 'start' | 'stop' | 'restart'>({
    fn: (action) =>
      apiRequest<ExternalApp>(`${pathOf(name)}/${action}`, {
        ...options,
        method: 'POST',
        // The dialog has asked before this runs.
        body: action === 'restart' ? { confirm: true } : undefined,
      }),
    invalidate: [externalAppsKey],
  })
}

export interface ExternalAppVolume {
  name: string
  container: string
  path: string
  /** A host folder mount that is not backed up; source is its host path. */
  skipped?: boolean
  source?: string
  backups: {
    id: string
    status: 'running' | 'succeeded' | 'failed' | 'canceled'
    size_bytes: number
    started_at: string
    error?: string
  }[]
}

export function useExternalAppVolumes(name: string) {
  return useQuery({
    queryKey: [...externalAppsKey, name, 'volumes'],
    queryFn: ({ signal }) =>
      apiRequest<ExternalAppVolume[]>(
        `${pathOf(name)}/volumes?include=skipped`,
        { ...options, signal },
      ),
    refetchInterval: pollMs('active'),
    retry: false,
  })
}

export function externalBackupUrl(name: string, volume: string, id: string) {
  return `${pathOf(name)}/volumes/${encodeURIComponent(volume)}/backups/${encodeURIComponent(id)}/download`
}

export function useBackupExternalVolume(name: string) {
  return useApiMutation<unknown, { volume: string; targetId: string }>({
    fn: ({ volume, targetId }) =>
      apiRequest<unknown>(
        `${pathOf(name)}/volumes/${encodeURIComponent(volume)}/backups`,
        { ...options, method: 'POST', body: { target_id: targetId } },
      ),
    invalidate: [externalAppsKey],
  })
}

export function useSetExternalAppProject(name: string) {
  return useApiMutation<ExternalApp, string>({
    fn: (projectId) =>
      apiRequest<ExternalApp>(`${pathOf(name)}/project`, {
        ...options,
        method: 'PUT',
        body: { project_id: projectId },
      }),
    invalidate: [externalAppsKey],
  })
}

export function useReleaseExternalApp() {
  const queryClient = useQueryClient()
  return useApiMutation<null, string>({
    fn: (name) =>
      apiRequest<null>(pathOf(name), { ...options, method: 'DELETE' }),
    invalidate: [adoptDiscoveryKey, containerKeys.all],
    // Exact: the released app's own page is still open and would refetch into a 404.
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: externalAppsKey, exact: true }),
    meta: { errorToast: false },
  })
}
