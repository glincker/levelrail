import { getStoredUsername } from '../lib/authStore'
import {
  infiniteQueryOptions,
  queryOptions,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { accountKeys } from './myAccess'
import { sessionKeys } from './security'
import { methodSignal } from '../lib/apiRequest'

// Poll cadence while a run is in flight; settled state stops polling.
const POLL_1000_MS = 1000

// Self-service account endpoints: internal/api/account_*.go.

export class AccountApiError extends ApiError {
  readonly code: string
  readonly body: unknown

  constructor(status: number, message: string, code: string, body: unknown) {
    super(status, message)
    this.name = 'AccountApiError'
    this.code = code
    this.body = body
  }
}

async function send<T>(
  method: string,
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const res = await fetch(path, {
    method,
    cache: 'no-store',
    headers:
      body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
    signal: methodSignal(method, signal),
  })
  if (!res.ok) {
    const parsed = (await res.json().catch(() => null)) as {
      error?: string
      code?: string
    } | null
    throw new AccountApiError(
      res.status,
      parsed?.error ?? `${path} failed: ${String(res.status)}`,
      parsed?.code ?? '',
      parsed,
    )
  }
  if (res.status === 204 || res.status === 202) {
    const text = await res.text()
    return (text === '' ? undefined : JSON.parse(text)) as T
  }
  return (await res.json()) as T
}

export const accountSelfKeys = {
  activity: ['account', 'activity'] as const,
  preferences: ['account', 'preferences'] as const,
  deleteCheck: ['account', 'delete-check'] as const,
  emailChange: ['account', 'email-change'] as const,
  linkedAccounts: ['account', 'linked-accounts'] as const,
}

export type ActivityKind =
  | 'sign_in'
  | 'security'
  | 'sessions'
  | 'tokens'
  | 'token_use'
  | 'account'
  | 'failed'
  | 'other'

export interface ActivityEntry {
  id: string
  at: string
  kind: ActivityKind
  event: string
  actor_type: string
  token_name?: string
  method: string
  path: string
  status_code: number
  remote_addr: string
  client_kind: string
}

interface ActivityPage {
  entries: ActivityEntry[]
  next_cursor?: string
}

export function activityQueryOptions(kind: ActivityKind | 'important' | 'all') {
  return infiniteQueryOptions({
    queryKey: [...accountSelfKeys.activity, kind],
    initialPageParam: '',
    queryFn: ({ signal, pageParam }) => {
      const q = new URLSearchParams({ limit: '25' })
      if (kind !== 'important') q.set('kind', kind)
      if (pageParam !== '') q.set('cursor', pageParam)
      return send<ActivityPage>(
        'GET',
        `/api/v1/auth/my-activity?${q}`,
        undefined,
        signal,
      )
    },
    getNextPageParam: (last) => last.next_cursor,
  })
}

export interface Preferences {
  timezone: string
  language: string
  theme: '' | 'light' | 'dark' | 'system'
  landing_page: string
  gravatar: boolean
}

export function preferencesQueryOptions() {
  return queryOptions({
    queryKey: accountSelfKeys.preferences,
    queryFn: ({ signal }) =>
      send<Preferences>('GET', '/api/v1/auth/preferences', undefined, signal),
    staleTime: 5 * 60_000,
  })
}

// Saves run one at a time, each merged onto the latest saved copy, so two controls
// changing different preferences at once cannot overwrite each other with stale fields.
let preferenceWrites: Promise<unknown> = Promise.resolve()

export function useSavePreferences() {
  const qc = useQueryClient()
  return useMutation<Preferences, AccountApiError, Partial<Preferences>>({
    mutationFn: (changes) => {
      // A save queued behind a slow one must not land on a different account after a sign-out.
      const owner = getStoredUsername()
      const run = async () => {
        if (getStoredUsername() !== owner) {
          throw new Error('The signed-in account changed before this save ran.')
        }
        const base = await qc.ensureQueryData(preferencesQueryOptions())
        const saved = await send<Preferences>(
          'PUT',
          '/api/v1/auth/preferences',
          {
            ...base,
            ...changes,
          },
        )
        qc.setQueryData(accountSelfKeys.preferences, saved)
        return saved
      }
      const next = preferenceWrites.then(run, run)
      preferenceWrites = next.catch(() => undefined)
      return next
    },
    onSuccess: (saved) => {
      qc.setQueryData(accountSelfKeys.preferences, saved)
      void qc.invalidateQueries({ queryKey: accountSelfKeys.activity })
    },
  })
}

export interface AccountExportJob {
  id: string
  status: 'pending' | 'ready' | 'failed'
  size_bytes?: number
  expires_at: string
}

export function useStartAccountExport() {
  return useMutation<AccountExportJob, AccountApiError>({
    mutationFn: () => send('POST', '/api/v1/auth/export'),
  })
}

export function accountExportQueryOptions(id: string | null) {
  return queryOptions({
    queryKey: ['account', 'export', id] as const,
    enabled: id !== null,
    queryFn: ({ signal }) =>
      send<AccountExportJob>(
        'GET',
        `/api/v1/auth/export/${encodeURIComponent(id ?? '')}`,
        undefined,
        signal,
      ),
    refetchInterval: (query) =>
      query.state.data?.status === 'pending' ? POLL_1000_MS : false,
  })
}

export function accountExportDownloadUrl(id: string): string {
  return `/api/v1/auth/export/${encodeURIComponent(id)}/download`
}

export type DeleteBlockerCode = 'last_user' | 'last_root' | 'team_owner'

export interface DeleteBlocker {
  code: DeleteBlockerCode
  resource_id?: string
  resource_name?: string
  fix_path: string
}

export interface DeleteCheck {
  can_delete: boolean
  email: string
  blockers: DeleteBlocker[]
}

export function deleteCheckQueryOptions() {
  return queryOptions({
    queryKey: accountSelfKeys.deleteCheck,
    queryFn: ({ signal }) =>
      send<DeleteCheck>(
        'GET',
        '/api/v1/auth/delete-account/check',
        undefined,
        signal,
      ),
  })
}

export function useDeleteAccount() {
  return useMutation<void, AccountApiError, { confirm: string }>({
    mutationFn: ({ confirm }) =>
      send('DELETE', '/api/v1/auth/account', { confirm }),
  })
}

export interface LinkSearch {
  link?: string
  linked?: string
  link_error?: string
}

export function parseLinkSearch(search: Record<string, unknown>): LinkSearch {
  const out: LinkSearch = {}
  for (const key of ['link', 'linked', 'link_error'] as const) {
    const value = search[key]
    if (typeof value === 'string' && value !== '') out[key] = value
  }
  return out
}

export interface LinkedAccount {
  provider: string
  kind?: 'saml'
  display_name?: string
  account_label?: string
  linked_at: string
  provider_enabled: boolean
  can_unlink: boolean
  blocked_reason?: string
}

export interface LinkedAccounts {
  linked: LinkedAccount[]
  available: { provider: string; kind?: 'saml'; display_name?: string }[]
  proof: 'step_up' | 'recent_sign_in'
}

export function linkedAccountsQueryOptions() {
  return queryOptions({
    queryKey: accountSelfKeys.linkedAccounts,
    queryFn: ({ signal }) =>
      send<LinkedAccounts>(
        'GET',
        '/api/v1/auth/linked-accounts',
        undefined,
        signal,
      ),
  })
}

export function useStartProviderLink() {
  return useMutation<{ authorize_url: string }, AccountApiError, string>({
    mutationFn: (provider) =>
      send(
        'POST',
        `/api/v1/auth/oauth/${encodeURIComponent(provider)}/link/start`,
        {},
      ),
  })
}

export function useUnlinkProvider() {
  const qc = useQueryClient()
  return useMutation<void, AccountApiError, string>({
    mutationFn: (provider) =>
      send('DELETE', `/api/v1/auth/link/${encodeURIComponent(provider)}`, {}),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: accountKeys.access })
      void qc.invalidateQueries({ queryKey: accountSelfKeys.linkedAccounts })
      void qc.invalidateQueries({ queryKey: accountSelfKeys.activity })
    },
  })
}

export function emailChangeStatusQueryOptions() {
  return queryOptions({
    queryKey: accountSelfKeys.emailChange,
    queryFn: ({ signal }) =>
      send<{ available: boolean }>(
        'GET',
        '/api/v1/auth/email-change',
        undefined,
        signal,
      ),
  })
}

export interface EmailChangeRequest {
  new_email: string
  password: string
  code?: string
}

export function useRequestEmailChange() {
  return useMutation<void, AccountApiError, EmailChangeRequest>({
    mutationFn: (req) => send('POST', '/api/v1/auth/email-change', req),
  })
}

export function useConfirmEmailChange() {
  const qc = useQueryClient()
  return useMutation<{ email: string }, AccountApiError, string>({
    mutationFn: (token) =>
      send('POST', '/api/v1/auth/email-change/confirm', { token }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: sessionKeys.all })
      void qc.invalidateQueries({ queryKey: accountSelfKeys.activity })
    },
  })
}
