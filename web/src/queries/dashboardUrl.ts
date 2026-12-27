// GET/PUT /api/v1/settings/dashboard-url (internal/api/dashboard_url.go).
import {
  queryOptions,
  useMutation,
  useQueryClient,
  useSuspenseQuery,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { signInKeys } from './signIn'

export const DASHBOARD_URL_ANCHOR = 'dashboard-url'

export interface DashboardUrlSetting {
  dashboard_url: string
  // The address to print in commands and links; missing when the server has none.
  effective_url?: string
  // Old dashboard addresses that still answer.
  previous_hosts?: string[]
  // When each old address stops by itself; a host without a date is missing.
  previous_host_stops?: Record<string, string>
}

export interface DashboardUrlUpdate {
  dashboard_url: string
  // Confirms that passkeys bound to the current host stop working.
  accept_passkey_reset?: boolean
  // Confirms an address the server cannot check itself.
  accept_unverified?: boolean
}

function isPasskeyResetConflict(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'passkeys_would_stop'
}

export function isUnverifiedUrlConflict(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'dashboard_url_unverified'
}

/** True for a refusal that PasskeyResetConfirm turns into a question. */
export function needsDashboardUrlConfirm(error: unknown): boolean {
  return isPasskeyResetConflict(error) || isUnverifiedUrlConflict(error)
}

export const dashboardUrlKey = ['settings', 'dashboard-url'] as const

export async function fetchDashboardUrl(): Promise<DashboardUrlSetting> {
  const res = await fetch('/api/v1/settings/dashboard-url')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch dashboard url failed: ${res.status}`),
    )
  }
  return (await res.json()) as DashboardUrlSetting
}

export async function updateDashboardUrl(
  setting: DashboardUrlUpdate,
): Promise<DashboardUrlSetting> {
  const res = await fetch('/api/v1/settings/dashboard-url', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(setting),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `update dashboard url failed: ${res.status}`),
    )
  }
  return (await res.json()) as DashboardUrlSetting
}

export async function stopPreviousDashboardHost(
  host: string,
): Promise<DashboardUrlSetting> {
  const res = await fetch(
    `/api/v1/settings/dashboard-url/previous-hosts/${encodeURIComponent(host)}`,
    { method: 'DELETE' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `stop old address failed: ${res.status}`),
    )
  }
  return (await res.json()) as DashboardUrlSetting
}

export function useStopPreviousDashboardHost() {
  const queryClient = useQueryClient()
  return useMutation<DashboardUrlSetting, ApiError, string>({
    mutationFn: stopPreviousDashboardHost,
    // The confirm dialog shows the refusal itself.
    meta: { errorToast: false },
    onSuccess: (updated) => {
      queryClient.setQueryData(dashboardUrlKey, updated)
    },
  })
}

export function dashboardUrlQueryOptions() {
  return queryOptions({
    queryKey: dashboardUrlKey,
    queryFn: fetchDashboardUrl,
    staleTime: 60_000,
  })
}

export function useDashboardUrl() {
  return useSuspenseQuery(dashboardUrlQueryOptions())
}

export function useUpdateDashboardUrl() {
  const queryClient = useQueryClient()
  return useMutation<DashboardUrlSetting, ApiError, DashboardUrlUpdate>({
    mutationFn: updateDashboardUrl,
    // Every caller shows its own error, and the passkey conflict opens a confirmation.
    meta: { errorToast: false },
    onSuccess: (updated) => {
      queryClient.setQueryData(dashboardUrlKey, updated)
      // Passkeys follow the URL at once, so their availability is stale too.
      void queryClient.invalidateQueries({ queryKey: signInKeys.options })
    },
  })
}
