// Moving every app to a new domain. Routes live in internal/api/routes_domain_moves.go.
import { queryOptions, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { appKeys } from './apps'
import { domainKeys } from './domains'
import { useApiMutation } from './useApiMutation'

export interface MoveHost {
  app: string
  old_host: string
  new_host: string
  dns?: 'ready' | 'missing' | 'elsewhere'
  record_by?: 'levelrail' | 'you'
  record_addresses?: string[]
  settings_copied: string[] | null
  settings_not_copied: string[] | null
  blockers: string[] | null
}

export interface MoveApp {
  app: string
  variables: string[] | null
  restart: boolean
  email_addresses_not_changed: string[] | null
  secrets_not_checked: string[] | null
  blockers: string[] | null
}

export interface MovePlan {
  from: string
  to: string
  hosts: MoveHost[] | null
  apps: MoveApp[] | null
  hidden_apps: number
  mail_domains_not_changed: string[] | null
  plan_hash: string
}

export interface MoveHostState extends MoveHost {
  state: string
  reason?: string
  detail?: string
  added_by_move: boolean
  redirected: boolean
}

export interface MoveAppState extends MoveApp {
  state: string
  reason?: string
  detail?: string
}

export interface DomainMove {
  id: string
  from: string
  to: string
  status:
    | 'running'
    | 'done'
    | 'needs_attention'
    | 'interrupted'
    | 'undoing'
    | 'undone'
  /** An undo was accepted, so the move only goes back. */
  undoing?: boolean
  hosts: MoveHostState[] | null
  apps: MoveAppState[] | null
  hidden_apps: number
  updated_at: string
}

const BASE = '/api/v1/domains/moves'
const POLL_MS = 3000

const domainMoveKeys = {
  all: ['domainMoves'] as const,
  list: () => [...domainMoveKeys.all, 'list'] as const,
  one: (id: string) => [...domainMoveKeys.all, id] as const,
}

const movePath = (id: string, step: 'progress' | 'resume' | 'undo') =>
  `${BASE}/${encodeURIComponent(id)}/${step}`

const isMoving = (status: DomainMove['status'] | undefined) =>
  status === 'running' || status === 'undoing'

export function domainMoveListQueryOptions() {
  return queryOptions({
    queryKey: domainMoveKeys.list(),
    queryFn: ({ signal }) =>
      apiRequest<{ moves: DomainMove[] | null }>(BASE, {
        fallbackMessage: 'list domain moves failed',
        signal,
      }),
  })
}

export function domainMoveQueryOptions(id: string) {
  return queryOptions({
    queryKey: domainMoveKeys.one(id),
    queryFn: ({ signal }) =>
      apiRequest<DomainMove>(movePath(id, 'progress'), {
        fallbackMessage: 'read domain move failed',
        signal,
      }),
    refetchInterval: (query) =>
      isMoving(query.state.data?.status) ? POLL_MS : false,
  })
}

export function usePlanDomainMove() {
  return useApiMutation({
    fn: (body: { from: string; to: string }) =>
      apiRequest<MovePlan>(`${BASE}/plan`, {
        method: 'POST',
        body,
        fallbackMessage: 'plan domain move failed',
      }),
    invalidate: [],
  })
}

function useMoveMutation<T>(run: (input: T) => Promise<DomainMove>) {
  const client = useQueryClient()
  return useApiMutation({
    fn: run,
    invalidate: [domainMoveKeys.list(), domainKeys.all, appKeys.all],
    onSuccess: (move) => {
      client.setQueryData(domainMoveKeys.one(move.id), move)
    },
  })
}

export function useStartDomainMove() {
  return useMoveMutation(
    (body: {
      from: string
      to: string
      plan_hash: string
      allow_proxied: boolean
    }) =>
      apiRequest<DomainMove>(BASE, {
        method: 'POST',
        body,
        fallbackMessage: 'start domain move failed',
      }),
  )
}

export function useResumeDomainMove() {
  return useMoveMutation((id: string) =>
    apiRequest<DomainMove>(movePath(id, 'resume'), {
      method: 'POST',
      body: {},
      fallbackMessage: 'resume domain move failed',
    }),
  )
}

export function useUndoDomainMove() {
  return useMoveMutation((move: { id: string; as_of: string }) =>
    apiRequest<DomainMove>(movePath(move.id, 'undo'), {
      method: 'POST',
      body: { as_of: move.as_of },
      fallbackMessage: 'undo domain move failed',
    }),
  )
}

// ref: eb5784c7c5d7
