import {
  queryOptions,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { RateLimitError, type LoginResult } from './auth'
import { stepUpWithPasskey } from './envProtection'
import { topicPollMs } from '@/lib/pollTier'
import { methodSignal } from '../lib/apiRequest'

// Sign in with a code, new-browser approval and trusted browsers
// (internal/api/login_code.go, login_approval.go, sign_in_requests.go).

// A fixed list on the server; what the client says about itself, so never proof.
export type SignInClientName =
  | 'desktop'
  | 'cli'
  | 'mcp'
  | 'edge'
  | 'opera'
  | 'firefox'
  | 'chrome'
  | 'safari'
  | 'curl'

export interface SignInCodeRequest {
  id: string
  requester_ip: string
  user_agent: string
  /** Absent when the client is unknown. */
  client_name?: SignInClientName
  created_at: string
  expires_at: string
  revealable: boolean
}

export interface SignInApprovalRequest {
  id: string
  requester_ip: string
  user_agent: string
  /** Absent when the client is unknown. */
  client_name?: SignInClientName
  created_at: string
  expires_at: string
}

export interface SignInRequests {
  codes: SignInCodeRequest[]
  approvals: SignInApprovalRequest[]
}

export interface TrustedDevice {
  id: string
  label: string
  ip: string
  created_at: string
  last_used_at: string
  expires_at: string
  current: boolean
}

export interface CodeLoginSettings {
  admins: boolean
  others: boolean
  saved: boolean
  new_device_approval: boolean
}

export type ApprovalPollStatus = 'pending' | 'approved' | 'denied' | 'expired'

export interface ApprovalPoll {
  status: ApprovalPollStatus
  expires_at?: string
  match_number?: number
  username?: string
  display_name?: string
  mfa_required?: boolean
  mfa_token?: string
  password_change_required?: boolean
}

export const signInKeys = {
  options: ['auth', 'login-options'] as const,
  requests: ['auth', 'sign-in-requests'] as const,
  devices: ['auth', 'trusted-devices'] as const,
  settings: ['settings', 'code-login'] as const,
}

async function send<T>(
  method: string,
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  // The public sign-in POSTs refuse anything but JSON, so a POST always sends it.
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
    const message = await readErrorMessage(res, `${path} failed: ${res.status}`)
    if (res.status === 429) {
      const parsed = Number.parseInt(res.headers.get('Retry-After') ?? '', 10)
      throw new RateLimitError(Number.isFinite(parsed) ? parsed : 0, message)
    }
    throw new ApiError(res.status, message)
  }
  if (res.status === 204) {
    return undefined as T
  }
  return (await res.json()) as T
}

export function loginOptionsQueryOptions() {
  return queryOptions({
    queryKey: signInKeys.options,
    queryFn: ({ signal }) =>
      send<{
        code_login: boolean
        trusted_device_days: number
        remember_days?: number
        remember_idle?: string
        email_configured: boolean
        sso_auto_redirect?: boolean
        sso_provider?: string
        passkeys?: boolean
        passkey_rp_id?: string
        passkey_off_reason?: string
        local_vm?: boolean
        install_kind?: 'host' | 'container' | 'synology'
      }>('GET', '/api/v1/auth/login-options', undefined, signal),
    staleTime: 60_000,
  })
}

export function requestLoginCode(username: string) {
  return send<{ message: string; expires_in: number }>(
    'POST',
    '/api/v1/auth/login-code/request',
    { username },
  )
}

export function redeemLoginCode(code: string) {
  return send<LoginResult>('POST', '/api/v1/auth/login-code/redeem', { code })
}

export function pollLoginApproval() {
  return send<ApprovalPoll>('POST', '/api/v1/auth/login-approval/poll')
}

export const APPROVAL_POLL_MS = 3000
const APPROVAL_POLL_MAX_MS = 15_000
// How long a resumed wait looks for a first answer before offering a restart.
export const APPROVAL_RESUME_DEADLINE_MS = 60_000

// A blip, a server error or a rate limit says nothing about the request.
export function isTransientPollError(error: unknown): boolean {
  if (!(error instanceof ApiError)) return true
  return error.status === 429 || error.status >= 500
}

// Never sooner than the normal pace, and never sooner than Retry-After.
export function approvalPollDelay(failures: number, error?: unknown): number {
  const backoff = Math.min(
    APPROVAL_POLL_MS * 2 ** Math.max(0, failures - 1),
    APPROVAL_POLL_MAX_MS,
  )
  const asked =
    error instanceof RateLimitError ? error.retryAfterSeconds * 1000 : 0
  return Math.max(backoff, asked)
}

export function signInRequestsQueryOptions() {
  return queryOptions({
    queryKey: signInKeys.requests,
    queryFn: ({ signal }) =>
      send<SignInRequests>(
        'GET',
        '/api/v1/auth/sign-in-requests',
        undefined,
        signal,
      ),
    refetchInterval: () => topicPollMs('active', 'inbox'),
  })
}

export interface CLIPairing {
  code: string
  expires_at: string
  server_url: string
}

export function createCLIPairing() {
  return send<CLIPairing>('POST', '/api/v1/auth/cli-pairing')
}

export function revealLoginCode(id: string) {
  return send<{ code: string; expires_at: string }>(
    'POST',
    `/api/v1/auth/sign-in-requests/codes/${encodeURIComponent(id)}/reveal`,
  )
}

// "Not me": cancels a waiting code.
export function useDenyLoginCode() {
  const qc = useQueryClient()
  return useMutation<undefined, Error, string>({
    mutationFn: (id) =>
      send(
        'POST',
        `/api/v1/auth/sign-in-requests/codes/${encodeURIComponent(id)}/deny`,
      ),
    onSettled: () => qc.invalidateQueries({ queryKey: signInKeys.requests }),
  })
}

export function useDecideApproval() {
  const qc = useQueryClient()
  return useMutation<
    undefined,
    Error,
    {
      id: string
      approve: boolean
      match?: number
      password?: string
      code?: string
      passkey?: boolean
    }
  >({
    mutationFn: async ({ id, approve, match, password, code, passkey }) => {
      // The grant is bound to this one sign-in and the server spends it on approval.
      if (approve && passkey) {
        await stepUpWithPasskey({
          action: 'manage',
          app: `login-approval:${id}`,
        })
      }
      return send(
        'POST',
        `/api/v1/auth/login-approvals/${encodeURIComponent(id)}/${approve ? 'approve' : 'deny'}`,
        approve
          ? passkey
            ? { step_up: { method: 'passkey' } }
            : password
              ? {
                  step_up: {
                    method: 'password',
                    password,
                    code: code || undefined,
                  },
                }
              : { match }
          : undefined,
      )
    },
    onSettled: () => qc.invalidateQueries({ queryKey: signInKeys.requests }),
  })
}

export function trustedDevicesQueryOptions() {
  return queryOptions({
    queryKey: signInKeys.devices,
    queryFn: async ({ signal }) =>
      (
        await send<{ devices: TrustedDevice[] }>(
          'GET',
          '/api/v1/auth/trusted-devices',
          undefined,
          signal,
        )
      ).devices,
  })
}

export function useRevokeTrustedDevice() {
  const qc = useQueryClient()
  return useMutation<undefined, ApiError, string>({
    mutationFn: (id) =>
      send('DELETE', `/api/v1/auth/trusted-devices/${encodeURIComponent(id)}`),
    onSettled: () => qc.invalidateQueries({ queryKey: signInKeys.devices }),
  })
}

export function codeLoginSettingsQueryOptions() {
  return queryOptions({
    queryKey: signInKeys.settings,
    queryFn: ({ signal }) =>
      send<CodeLoginSettings>(
        'GET',
        '/api/v1/settings/auth/code-login',
        undefined,
        signal,
      ),
  })
}

export function useUpdateCodeLoginSettings() {
  const qc = useQueryClient()
  return useMutation<
    CodeLoginSettings,
    ApiError,
    Partial<Pick<CodeLoginSettings, 'admins' | 'others'>>
  >({
    mutationFn: (body) =>
      send<CodeLoginSettings>('PUT', '/api/v1/settings/auth/code-login', body),
    onSuccess: (data) => {
      qc.setQueryData(signInKeys.settings, data)
    },
  })
}
