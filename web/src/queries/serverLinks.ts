// Links between two servers (internal/api/server_links.go). Everything that adds access needs a step-up.
import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '../lib/pollTier'
import type { StepUpScope } from './envProtection'
import { useApiMutation } from './useApiMutation'

export const SERVER_LINKS_STEP_UP: StepUpScope = {
  action: 'manage',
  app: 'server-links',
}

export interface ServerLinkGrant {
  kind: string
  target: string
  mode?: string
}

export interface ServerLink {
  id: string
  name: string
  role: 'listen' | 'dial'
  address?: string
  state: 'pending' | 'active' | 'suspended' | 'revoked'
  state_reason?: string
  peer_name?: string
  peer_fingerprint?: string
  grants: ServerLinkGrant[]
  pairing_expires_at?: string
  local_confirmed_at?: string
  peer_confirmed_at?: string
  created_by: string
  created_at: string
  last_seen_at?: string
}

export interface ServerLinksList {
  available: boolean
  reason?: string
  emergency_locked: boolean
  links: ServerLink[]
}

export interface ServerLinkPairing {
  phrase: string
  peer_name: string
  peer_fingerprint: string
}

export const serverLinkKeys = {
  all: ['server-links'] as const,
  list: () => [...serverLinkKeys.all, 'list'] as const,
  pairing: (id: string) => [...serverLinkKeys.all, 'pairing', id] as const,
}

const BASE = '/api/v1/server-links'

function call<T>(
  path: string,
  method?: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  return apiRequest<T>(`${BASE}${path}`, {
    method,
    body,
    fallbackMessage: 'server links',
    signal,
  })
}

const linkPath = (id: string, action = '') =>
  `/${encodeURIComponent(id)}${action}`

export const serverLinksQueryOptions = () =>
  queryOptions({
    queryKey: serverLinkKeys.list(),
    queryFn: ({ signal }) =>
      call<ServerLinksList>('', undefined, undefined, signal),
    refetchInterval: pollMs('active'),
  })

export function useServerLinks() {
  return useQuery(serverLinksQueryOptions())
}

export function isPairingNotReady(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'link_pairing_not_ready'
}

// Polls while the other server has not used the invitation yet.
export function useServerLinkPairing(id: string) {
  return useQuery({
    queryKey: serverLinkKeys.pairing(id),
    queryFn: ({ signal }) =>
      call<ServerLinkPairing>(
        linkPath(id, '/pairing'),
        undefined,
        undefined,
        signal,
      ),
    retry: false,
    gcTime: 0,
    refetchInterval: (query) =>
      isPairingNotReady(query.state.error) ? pollMs('live') : false,
  })
}

export interface ServerLinkPeerApp {
  project: string
  name: string
  health: string
  version?: string
  last_deploy_result?: string
  last_deploy_at?: string
}

// The other server's own claims: information, not proof.
export interface ServerLinkPeerStatus {
  link_id: string
  server_version?: string
  observed_at?: string
  apps: ServerLinkPeerApp[] | null
  truncated: boolean
}

export function isPeerOffline(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'link_peer_offline'
}

export function useServerLinkPeerStatus(id: string) {
  return useQuery({
    queryKey: [...serverLinkKeys.all, 'status', id] as const,
    queryFn: ({ signal }) =>
      call<ServerLinkPeerStatus>(
        linkPath(id, '/status'),
        undefined,
        undefined,
        signal,
      ),
    retry: false,
    refetchInterval: pollMs('steady'),
  })
}

// Errors are shown in place, and a step-up refusal is not an error to report.
const quiet = { errorToast: false }
const invalidate = [serverLinkKeys.all]

export function useInviteServerLink() {
  return useApiMutation<
    { link: ServerLink; invitation: string },
    { name: string; address: string }
  >({
    meta: quiet,
    gcTime: 0,
    fn: (body) => call('/invitations', 'POST', body),
    invalidate: [serverLinkKeys.list()],
  })
}

export function useAcceptServerLink() {
  return useApiMutation<
    { link: ServerLink },
    { name: string; invitation: string }
  >({
    meta: quiet,
    gcTime: 0,
    fn: (body) => call('/accept', 'POST', body),
    invalidate: [serverLinkKeys.list()],
  })
}

export function useConfirmServerLink(id: string) {
  return useApiMutation<
    ServerLink,
    { phrase: string; grants: ServerLinkGrant[] }
  >({
    meta: quiet,
    fn: (body) => call(linkPath(id, '/confirm'), 'POST', body),
    invalidate,
  })
}

export function useSetServerLinkGrants(id: string) {
  return useApiMutation<ServerLink, ServerLinkGrant[]>({
    meta: quiet,
    fn: (grants) => call(linkPath(id, '/grants'), 'PUT', { grants }),
    invalidate,
  })
}

export function useSuspendServerLink() {
  return useApiMutation<ServerLink, string>({
    fn: (id) => call(linkPath(id, '/suspend'), 'POST', {}),
    invalidate,
  })
}

export function useResumeServerLink() {
  return useApiMutation<ServerLink, string>({
    meta: quiet,
    fn: (id) => call(linkPath(id, '/resume'), 'POST', {}),
    invalidate,
  })
}

export function useRevokeServerLink() {
  return useApiMutation<null, string>({
    meta: quiet,
    fn: (id) => call(linkPath(id), 'DELETE'),
    invalidate,
  })
}

// ref: 8ecfc1babaa8
