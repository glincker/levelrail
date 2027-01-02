import { currentBrowserPushEndpoint } from '../lib/clearUserStorage'
import {
  queryOptions,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { TrustedDevice } from './signIn'
import { methodSignal } from '../lib/apiRequest'

// Security center (internal/api/security_*.go).

export type PostureSeverity = 'critical' | 'high' | 'medium' | 'low' | 'info'
export type PostureStatus = 'pass' | 'fail' | 'unknown'

export interface PostureFix {
  kind: 'link' | 'action'
  link?: string
  action?: string
  params?: Record<string, string>
  cli?: string
}

export interface PostureItem {
  id: string
  severity: PostureSeverity
  status: PostureStatus
  count: number
  subjects?: string[]
  detail?: string
  fix?: PostureFix
  recommended?: boolean
}

export interface PostureCounts {
  critical: number
  high: number
  medium: number
  low: number
  unknown: number
  passing: number
  recommended?: number
}

export interface SecurityPosture {
  score: number
  grade: string
  generated_at: string
  counts: PostureCounts
  full: boolean
  items: PostureItem[]
  account: PostureItem[]
}

export type ApprovalScope = 'password_only' | 'all_methods'

export type ApprovalWithoutSession = 'allow' | 'hold'
export type ApprovalChannel = 'approve_token' | 'host_command'

export interface SecurityPolicy {
  approval_scope: ApprovalScope
  approval_without_session: ApprovalWithoutSession
  approval_channels: ApprovalChannel[]
  approval_hold_note?: string
  max_token_lifetime_days: number
  warn_unused_days: number
  disable_unused_days: number
  sources: Record<string, string>
  new_device_approval: boolean
  notice_grace_days: number
}

export type SecurityPolicyUpdate = Partial<
  Pick<
    SecurityPolicy,
    | 'approval_scope'
    | 'approval_without_session'
    | 'max_token_lifetime_days'
    | 'warn_unused_days'
    | 'disable_unused_days'
  >
> & { confirm_host_access?: boolean }

// The dashboard confirms it is you first; the grant is scoped to this app id.
export const approvalPolicyStepUp = {
  action: 'manage',
  app: 'security-policy',
} as const

export type DeviceClass = 'desktop' | 'tablet' | 'mobile' | 'cli' | 'api'

export interface SessionEntry {
  id: string
  browser: string
  ip: string
  network: string
  device_class?: DeviceClass
  created_at: string
  last_seen_at: string
  expires_at: string
  remembered?: boolean
  // When the session ends however busy it is; expires_at can slide with use.
  ends_at?: string
  current: boolean
  // Used recently enough to approve a new browser.
  can_approve: boolean
  binding?: SessionBinding
}

/** SessionBinding is the coarse sign-in fingerprint and the last change seen. */
export interface SessionBinding {
  browser: string
  network: string
  mismatch?: string
  mismatch_at?: string
}

export interface SessionToken {
  id: string
  name: string
  abilities: string[]
  created_at: string
  last_used_at?: string
  expires_at?: string
}

export interface SecuritySessions {
  user_id: string
  self: boolean
  sessions: SessionEntry[]
  trusted_devices: TrustedDevice[]
  tokens: SessionToken[]
}

export interface AccountSecurity {
  require_new_device_approval: boolean
  reset_flagged: boolean
  reset_flagged_at?: string
  reset_flag_reason?: string
}

export const securityKeys = {
  posture: ['security', 'posture'] as const,
  policy: ['security', 'policy'] as const,
  account: ['security', 'account'] as const,
  host: ['security', 'host-hardening'] as const,
  sessions: (userId: string) => ['security', 'sessions', userId] as const,
}

async function send<T>(
  method: string,
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const payload = body === undefined && method === 'POST' ? {} : body
  const res = await fetch(path, {
    method,
    headers:
      payload === undefined
        ? undefined
        : { 'Content-Type': 'application/json' },
    body: payload === undefined ? undefined : JSON.stringify(payload),
    signal: methodSignal(method, signal),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${path} failed: ${res.status}`),
    )
  }
  if (res.status === 204) {
    return undefined as T
  }
  return (await res.json()) as T
}

function withUser(path: string, userId: string): string {
  return userId === '' ? path : `${path}?user_id=${encodeURIComponent(userId)}`
}

export function postureQueryOptions() {
  return queryOptions({
    queryKey: securityKeys.posture,
    queryFn: ({ signal }) =>
      send<SecurityPosture>(
        'GET',
        '/api/v1/security/posture',
        undefined,
        signal,
      ),
  })
}

export type HostCheckId =
  'ssh_password_login' | 'ssh_root_login' | 'unattended_security_updates'

export interface HostCheck {
  id: HostCheckId
  status: PostureStatus
  reason?: string
  value?: string
  source?: string
}

export interface HostPlanStep {
  id: string
  check: string
  title: string
  commands: string[]
}

export interface HostHardening {
  available: boolean
  report?: { distro?: string; checks: HostCheck[] }
  plan?: { lockout_risk: boolean; steps: HostPlanStep[] }
}

export function hostHardeningQueryOptions() {
  return queryOptions({
    queryKey: securityKeys.host,
    queryFn: ({ signal }) =>
      send<HostHardening>(
        'GET',
        '/api/v1/security/host-hardening',
        undefined,
        signal,
      ),
  })
}

export function securityPolicyQueryOptions() {
  return queryOptions({
    queryKey: securityKeys.policy,
    queryFn: ({ signal }) =>
      send<SecurityPolicy>('GET', '/api/v1/security/policy', undefined, signal),
  })
}

export function accountSecurityQueryOptions() {
  return queryOptions({
    queryKey: securityKeys.account,
    queryFn: ({ signal }) =>
      send<AccountSecurity>(
        'GET',
        '/api/v1/security/account',
        undefined,
        signal,
      ),
  })
}

export function securitySessionsQueryOptions(userId: string) {
  return queryOptions({
    queryKey: securityKeys.sessions(userId),
    queryFn: ({ signal }) =>
      send<SecuritySessions>(
        'GET',
        withUser('/api/v1/security/sessions', userId),
        undefined,
        signal,
      ),
  })
}

function useInvalidateSecurity() {
  const qc = useQueryClient()
  return () => qc.invalidateQueries({ queryKey: ['security'] })
}

export interface HstsHost {
  host: string
  verified: boolean
  issuer?: string
  error?: string
}

export interface HstsStatus {
  enabled: boolean
  ready: boolean
  hosts: HstsHost[]
  warnings?: string[]
  error?: string
}

export function hstsQuery() {
  return queryOptions({
    queryKey: ['security', 'hsts'],
    queryFn: ({ signal }) =>
      send<HstsStatus>('GET', '/api/v1/security/hsts', undefined, signal),
    staleTime: 0,
    gcTime: 0,
  })
}

export function useSetHsts() {
  const invalidate = useInvalidateSecurity()
  return useMutation<HstsStatus, ApiError, boolean>({
    mutationFn: (enabled) =>
      send<HstsStatus>('PUT', '/api/v1/security/hsts', { enabled }),
    onSettled: invalidate,
  })
}

export function useUpdateSecurityPolicy() {
  const invalidate = useInvalidateSecurity()
  return useMutation<SecurityPolicy, ApiError, SecurityPolicyUpdate>({
    mutationFn: (body) =>
      send<SecurityPolicy>('PUT', '/api/v1/security/policy', body),
    onSettled: invalidate,
  })
}

export function useUpdateAccountSecurity() {
  const invalidate = useInvalidateSecurity()
  return useMutation<AccountSecurity, ApiError, boolean>({
    mutationFn: (on) =>
      send<AccountSecurity>('PUT', '/api/v1/security/account', {
        require_new_device_approval: on,
      }),
    onSettled: invalidate,
  })
}

export function useRevokeSession() {
  const invalidate = useInvalidateSecurity()
  return useMutation<undefined, ApiError, { id: string; userId: string }>({
    mutationFn: ({ id, userId }) =>
      send(
        'DELETE',
        withUser(`/api/v1/security/sessions/${encodeURIComponent(id)}`, userId),
      ),
    onSettled: invalidate,
  })
}

export function useRevokeOtherSessions() {
  const invalidate = useInvalidateSecurity()
  return useMutation<{ revoked: number }, ApiError, string>({
    mutationFn: async (userId) => {
      const endpoint = await currentBrowserPushEndpoint()
      return send(
        'POST',
        withUser('/api/v1/security/sessions/revoke-others', userId),
        endpoint ? { push_endpoint: endpoint } : undefined,
      )
    },
    onSettled: invalidate,
  })
}

export function disownSignIn(token: string) {
  return send<{ session_revoked: boolean }>(
    'POST',
    '/api/v1/auth/sign-in-alert/disown',
    { token },
  )
}

export function useDisownSignIn() {
  return useMutation<{ session_revoked: boolean }, ApiError, string>({
    mutationFn: disownSignIn,
  })
}

export interface AdvisoryMatch {
  app: string
  image: string
  digest?: string
  advisory_id: string
  severity: PostureSeverity
  summary: string
  fixed_in?: string
  reference?: string
  hint: string
}

export interface AdvisoriesResource {
  enabled: boolean
  signature?: 'unsigned' | 'verified' | 'invalid'
  source?: string
  loaded_at?: string
  generated_at?: string
  error?: string
  entries: { id: string }[]
  matches: AdvisoryMatch[]
}

export function advisoriesQueryOptions() {
  return queryOptions({
    queryKey: ['security', 'advisories'] as const,
    queryFn: ({ signal }) =>
      send<AdvisoriesResource>(
        'GET',
        '/api/v1/security/advisories',
        undefined,
        signal,
      ),
  })
}

export interface AdvisoryRefreshResult {
  pending_approval?: { id: string }
  deploy_id?: string
}

// Posts to the deploy-ability refresh endpoint; a protected environment answers
// 202 with a pending approval instead of deploying.
export function useAdvisoryRefresh() {
  const queryClient = useQueryClient()
  return useMutation<AdvisoryRefreshResult, ApiError, string>({
    mutationFn: (app) =>
      send<AdvisoryRefreshResult>(
        'POST',
        `/api/v1/apps/${encodeURIComponent(app)}/advisory-refresh`,
        { confirm: true },
      ),
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: ['security', 'advisories'] }),
  })
}
