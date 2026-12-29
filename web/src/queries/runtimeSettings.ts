// Queries and mutations for /api/v1/settings/runtime.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { beginRestart } from '../lib/restartTracker'
import type { SystemRestartInfo } from './systemRestart'
import type {
  RuntimeOnboardingResponse,
  RuntimeSetting,
  RuntimeSettingsResponse,
  RuntimeSettingWrite,
} from '../types/runtimeSettings'
import { readSignal } from '../lib/apiRequest'

const BASE = '/api/v1/settings/runtime'

export const runtimeSettingsKeys = {
  all: ['runtime-settings'] as const,
  list: () => [...runtimeSettingsKeys.all, 'list'] as const,
  subset: (keys: readonly string[]) =>
    [...runtimeSettingsKeys.all, 'subset', ...keys] as const,
  onboarding: () => [...runtimeSettingsKeys.all, 'onboarding'] as const,
}

async function json<T>(res: Response, what: string): Promise<T> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

function send(method: string, body?: unknown): RequestInit {
  if (body === undefined) return { method }
  return {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  }
}

// The full catalog is large, so only the settings page asks without keys.
export function runtimeSettingsQueryOptions(keys?: readonly string[]) {
  const wanted = keys ? [...new Set(keys)].sort() : null
  const url = wanted
    ? `${BASE}?keys=${wanted.map(encodeURIComponent).join(',')}`
    : BASE
  return queryOptions({
    queryKey: wanted
      ? runtimeSettingsKeys.subset(wanted)
      : runtimeSettingsKeys.list(),
    queryFn: async ({ signal }) =>
      json<RuntimeSettingsResponse>(
        await fetch(url, { signal: readSignal(signal) }),
        'fetch runtime settings',
      ),
    staleTime: 10_000,
  })
}

export function useRuntimeSettings(keys?: readonly string[]) {
  return useQuery(runtimeSettingsQueryOptions(keys))
}

export function runtimeOnboardingQueryOptions() {
  return queryOptions({
    queryKey: runtimeSettingsKeys.onboarding(),
    queryFn: async ({ signal }) =>
      json<RuntimeOnboardingResponse>(
        await fetch(`${BASE}/onboarding`, { signal: readSignal(signal) }),
        'fetch runtime settings review',
      ),
    staleTime: 10_000,
  })
}

/** Never throws into the setup guide: the panel hides itself on error. */
export function useRuntimeOnboarding() {
  return useQuery({ ...runtimeOnboardingQueryOptions(), retry: false })
}

function useInvalidate() {
  const queryClient = useQueryClient()
  return () =>
    queryClient.invalidateQueries({ queryKey: runtimeSettingsKeys.all })
}

// Thrown when the server says a write or reset weakens a protection and needs an explicit yes.
export class ResetConfirmationError extends ApiError {}

async function throwIfConfirmation(res: Response) {
  if (res.status !== 400) return
  const body = (await res
    .clone()
    .json()
    .catch(() => null)) as { code?: string; error?: string } | null
  if (body?.code === 'confirmation_required') {
    throw new ResetConfirmationError(400, body.error ?? 'confirmation required')
  }
}

// Thrown on a 409 setting_conflict; carries the setting as it is now so the caller can re-apply.
export class SettingConflictError extends ApiError {
  readonly current: RuntimeSetting
  constructor(message: string, current: RuntimeSetting) {
    super(409, message)
    this.current = current
  }
}

async function throwIfConflict(res: Response) {
  if (res.status !== 409) return
  const body = (await res
    .clone()
    .json()
    .catch(() => null)) as {
    code?: string
    error?: string
    current?: RuntimeSetting
  } | null
  if (body?.code === 'setting_conflict' && body.current) {
    throw new SettingConflictError(
      body.error ?? 'setting changed',
      body.current,
    )
  }
}

export function useSetRuntimeSetting() {
  const invalidate = useInvalidate()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: async (v: {
      key: string
      value: RuntimeSettingWrite
      confirmWeakening?: boolean
      expectUpdatedAt?: string
      expectValue?: RuntimeSettingWrite
    }) => {
      const res = await fetch(
        `${BASE}/${encodeURIComponent(v.key)}`,
        send('PUT', {
          value: v.value,
          ...(v.confirmWeakening ? { confirm_weakening: true } : {}),
          ...(v.expectUpdatedAt
            ? { expect_updated_at: v.expectUpdatedAt }
            : v.expectValue !== undefined
              ? { expect_value: v.expectValue }
              : {}),
        }),
      )
      await throwIfConfirmation(res)
      await throwIfConflict(res)
      return json<RuntimeSetting>(res, 'save setting')
    },
    onSuccess: invalidate,
  })
}

export function useResetRuntimeSetting() {
  const invalidate = useInvalidate()
  return useMutation({
    mutationFn: async (v: { key: string; confirmWeakening?: boolean }) => {
      const res = await fetch(
        `${BASE}/${encodeURIComponent(v.key)}${
          v.confirmWeakening ? '?confirm_weakening=true' : ''
        }`,
        send('DELETE'),
      )
      await throwIfConfirmation(res)
      return json<RuntimeSetting>(res, 'reset setting')
    },
    onSuccess: invalidate,
  })
}

export function useApplyRuntimeSettings() {
  return useMutation({
    meta: { errorToast: false },
    mutationFn: async () =>
      json<SystemRestartInfo>(
        await fetch(`${BASE}/apply`, send('POST')),
        'restart',
      ),
    onSuccess: (info) => {
      beginRestart(info.boot_id)
    },
  })
}

export function useAckRuntimeOnboarding() {
  const invalidate = useInvalidate()
  return useMutation({
    mutationFn: async () => {
      const res = await fetch(`${BASE}/onboarding/ack`, send('POST'))
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `acknowledge failed: ${res.status}`),
        )
      }
    },
    onSuccess: invalidate,
  })
}
