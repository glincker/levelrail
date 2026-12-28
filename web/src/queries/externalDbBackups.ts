import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface ExternalBackupSchedule {
  target_id: string
  schedule: string
  timezone?: string
  retain?: number
  retain_days?: number
  paused?: boolean
}

export interface ExternalBackupRun {
  id: string
  target_id: string
  status: string
  size_bytes?: number
  error?: string
  started_at: string
  test_status?: string
  test_detail?: string
}

export interface ExternalBackups {
  schedule?: ExternalBackupSchedule
  runs: ExternalBackupRun[]
}

const base = (name: string) =>
  `/api/v1/external-databases/${encodeURIComponent(name)}`

function send<T>(method: string, path: string, body?: unknown): Promise<T> {
  return apiRequest<T>(path, {
    method,
    body,
    fallbackMessage: 'external database backup request failed',
  })
}

const key = (name: string) => ['external-db-backups', name] as const

export function useExternalBackups(name: string) {
  return useQuery({
    queryKey: key(name),
    queryFn: () => send<ExternalBackups>('GET', `${base(name)}/backups`),
    retry: false,
    // Poll only while a run or a restore test is in flight.
    refetchInterval: (q) =>
      q.state.data?.runs.some(
        (r) => r.status === 'running' || r.test_status === 'running',
      )
        ? 3000
        : false,
  })
}

function useBackupMutation<V>(name: string, fn: (v: V) => Promise<unknown>) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: fn,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: key(name) })
    },
  })
}

export function useRunExternalBackup(name: string) {
  return useBackupMutation(name, (targetId: string) =>
    send('POST', `${base(name)}/backups`, { target_id: targetId }),
  )
}

export function useSaveExternalSchedule(name: string) {
  return useBackupMutation(name, (body: ExternalBackupSchedule) =>
    send('PUT', `${base(name)}/backup-schedule`, body),
  )
}

export function useClearExternalSchedule(name: string) {
  return useBackupMutation(name, () =>
    send('DELETE', `${base(name)}/backup-schedule`),
  )
}

export function useTestExternalBackup(name: string) {
  return useBackupMutation(name, (runId: string) =>
    send(
      'POST',
      `${base(name)}/backups/${encodeURIComponent(runId)}/restore-test`,
    ),
  )
}
