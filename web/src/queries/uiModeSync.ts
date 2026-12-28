import { queryOptions } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { isStoredMode } from '../lib/usage/modes'
import { readSignal } from '../lib/apiRequest'

// Per-user mode override: internal/api/me_ui_mode.go.
const ENDPOINT = '/api/v1/me/preferences/ui-mode'

/** available is false when the server has no store or refuses the caller; the local cache then stands alone. */
export type ServerUiMode =
  { available: false } | { available: true; mode: string | null }

async function failure(res: Response): Promise<ApiError> {
  const body = (await res.json().catch(() => null)) as { error?: string } | null
  return new ApiError(
    res.status,
    body?.error ?? `mode sync failed: ${String(res.status)}`,
  )
}

export async function fetchServerUiMode(
  signal?: AbortSignal,
): Promise<ServerUiMode> {
  const res = await fetch(ENDPOINT, {
    cache: 'no-store',
    signal: readSignal(signal),
  })
  if (res.status === 404 || res.status === 403 || res.status === 501) {
    return { available: false }
  }
  if (!res.ok) throw await failure(res)
  const body = (await res.json()) as { mode?: unknown } | null
  return {
    available: true,
    mode: isStoredMode(body?.mode) ? body.mode : null,
  }
}

export async function putServerUiMode(mode: string): Promise<void> {
  const res = await fetch(ENDPOINT, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ mode }),
  })
  if (!res.ok) throw await failure(res)
}

export async function deleteServerUiMode(): Promise<void> {
  const res = await fetch(ENDPOINT, { method: 'DELETE' })
  if (!res.ok && res.status !== 404) throw await failure(res)
}

export const serverUiModeKey = ['me', 'preferences', 'ui-mode'] as const

export function serverUiModeQueryOptions() {
  return queryOptions({
    queryKey: serverUiModeKey,
    queryFn: ({ signal }) => fetchServerUiMode(signal),
    staleTime: Infinity,
    retry: false,
  })
}
