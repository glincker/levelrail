import { ApiError, readErrorMessage } from '../lib/apiError'
import type { AppDetail } from '../types/appDetail'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'

/** Starts a stopped app on its released settings, or with a plan also releases exactly the changes that were shown. */
async function startOnRelease(name: string, plan: string): Promise<AppDetail> {
  const query =
    plan === '' ? '' : `?release_changes=${encodeURIComponent(plan)}`
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(name)}/start${query}`,
    { method: 'POST' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `start app failed: ${res.status}`),
    )
  }
  return (await res.json()) as AppDetail
}

export function useStartOnRelease(name: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (plan: string) => startOnRelease(name, plan),
    // A refusal for a changed plan needs the new list too.
    invalidate: [appKeys.detail(name), appKeys.list()],
    invalidateOnError: [appKeys.detail(name), appKeys.list()],
  })
}

// ref: 727a57eebfc2
