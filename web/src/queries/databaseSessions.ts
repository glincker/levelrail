// Live sessions of a SQL database (internal/api/database_sessions.go). Needs
// query access to read and write access to stop a session.

import { useQuery } from '@tanstack/react-query'
import { databaseKeys } from './databases'
import { apiRequest } from '../lib/apiRequest'
import { ApiError, shouldRetryQuery } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

export interface DatabaseSession {
  pid: number
  started: string
  user?: string
  application?: string
  levelrail_app?: string
  state?: string
  transaction_seconds: number
  state_seconds: number
  statement?: string
  statement_id?: string
  blocked_by: number[] | null
  protected?: 'replication' | 'backup' | 'maintenance' | 'levelrail'
  rolling_back?: boolean
  can_act: boolean
}

export interface SessionNode {
  pid: number
  unknown?: boolean
  blocks: SessionNode[] | null
}

export interface LockBlindSpot {
  locks: 'row' | 'metadata'
  cause: 'no_grant' | 'timeout' | 'unsupported' | 'disabled' | 'failed'
  detail?: string
}

export interface DatabaseSessions {
  sessions: DatabaseSession[] | null
  tree: SessionNode[] | null
  by_app: { app: string; connections: number }[] | null
  max_connections: number
  used_connections: number
  access: {
    blind_spots: LockBlindSpot[] | null
    missing_grants: string[] | null
  }
  truncated: boolean
  may_act: boolean
  poll_seconds: number
}

export interface SessionTimeout {
  name: string
  current: string
  suggested: string
  optional?: boolean
}

export interface SessionsDiagnosis {
  diagnosis: {
    status: 'blocked' | 'idle_transaction' | 'connections' | 'unknown' | 'clear'
    root?: DatabaseSession
    waiting: number
    top_app?: string
    top_app_connections: number
    used_percent: number
    connections_high: boolean
  }
  timeouts: SessionTimeout[] | null
  other_changes_staged: boolean
  pooler_suggested: boolean
  may_act: boolean
}

export type SessionAction = 'cancel' | 'end'

export interface SessionStop {
  action: SessionAction
  session: DatabaseSession
}

export interface SessionStopResult {
  same_app_blocking: boolean
}

export interface TimeoutChange {
  name: string
  old: string
  new: string
}

const sessionKeys = {
  all: (name: string) => [...databaseKeys.detail(name), 'sessions'] as const,
}

function basePath(name: string): string {
  return `/api/v1/databases/${encodeURIComponent(name)}/sessions`
}

function retry(count: number, error: Error): boolean {
  return (
    !(
      error instanceof ApiError &&
      (error.status < 500 || error.code === 'connections_exhausted')
    ) && shouldRetryQuery(count, error)
  )
}

// react-query pauses the interval while the tab is hidden.
export function useDatabaseSessions(name: string) {
  return useQuery({
    queryKey: [...sessionKeys.all(name), 'list'] as const,
    queryFn: ({ signal }) =>
      apiRequest<DatabaseSessions>(basePath(name), {
        signal,
        priority: 'low',
        fallbackMessage: 'fetch sessions failed',
      }),
    refetchInterval: (q) =>
      q.state.data ? q.state.data.poll_seconds * 1000 : false,
    retry,
  })
}

export function useSessionsDiagnosis(name: string, pollSeconds: number) {
  return useQuery({
    queryKey: [...sessionKeys.all(name), 'diagnosis'] as const,
    queryFn: ({ signal }) =>
      apiRequest<SessionsDiagnosis>(`${basePath(name)}/diagnosis`, {
        signal,
        priority: 'low',
        fallbackMessage: 'diagnose sessions failed',
      }),
    enabled: pollSeconds > 0,
    refetchInterval: pollSeconds > 0 ? pollSeconds * 1000 : false,
    retry,
  })
}

export function useStopSession(name: string) {
  return useApiMutation({
    fn: ({ action, session }: SessionStop) =>
      apiRequest<SessionStopResult>(
        `${basePath(name)}/${session.pid}/${action}`,
        {
          method: 'POST',
          body: {
            started: session.started,
            statement_id: session.statement_id,
          },
          fallbackMessage: `${action} session failed`,
        },
      ),
    invalidate: [sessionKeys.all(name)],
    invalidateOnError: [sessionKeys.all(name)],
  })
}

export function useSetSessionTimeouts(name: string) {
  return useApiMutation({
    fn: (changes: TimeoutChange[]) =>
      apiRequest<{ changes: TimeoutChange[] }>(`${basePath(name)}/timeouts`, {
        method: 'POST',
        body: {
          set: Object.fromEntries(changes.map((c) => [c.name, c.new])),
          expected: Object.fromEntries(changes.map((c) => [c.name, c.old])),
          confirm: true,
        },
        fallbackMessage: 'set timeouts failed',
      }),
    invalidate: [databaseKeys.detail(name)],
    invalidateOnError: [databaseKeys.detail(name)],
  })
}

// ref: a7e950d3e759
