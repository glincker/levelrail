import { queryOptions } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import {
  parseShellMode,
  parseViewMode,
  type ShellMode,
  type ViewMode,
  type ViewModes,
  type ViewSurface,
} from '../lib/viewMode'
import { readSignal } from '../lib/apiRequest'

const ENDPOINT = '/api/v1/me/preferences/view-mode'

// available is false when the server has no store or refuses the caller.
export type ServerViewModes =
  | { available: false }
  | { available: true; modes: ViewModes; shell?: ShellMode }

export async function fetchViewModes(
  signal?: AbortSignal,
): Promise<ServerViewModes> {
  const res = await fetch(ENDPOINT, {
    cache: 'no-store',
    signal: readSignal(signal),
  })
  if (res.status === 404 || res.status === 403 || res.status === 501) {
    return { available: false }
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      `view mode sync failed: ${String(res.status)}`,
    )
  }
  const body = (await res.json()) as Record<string, unknown> | null
  return {
    available: true,
    modes: {
      project: parseViewMode(body?.project),
      infra: parseViewMode(body?.infra),
    },
    shell: parseShellMode(body?.shell),
  }
}

export async function putViewMode(
  surface: ViewSurface,
  mode: ViewMode,
): Promise<void> {
  const res = await fetch(ENDPOINT, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ surface, mode }),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      `view mode sync failed: ${String(res.status)}`,
    )
  }
}

export async function putShellMode(mode: ShellMode): Promise<void> {
  const res = await fetch(ENDPOINT, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ surface: 'shell', mode }),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      `shell mode sync failed: ${String(res.status)}`,
    )
  }
}

export interface OfferInputs {
  available: boolean
  mode: ShellMode
  accountLoaded: boolean
  accountShell?: ShellMode
  locallyHidden: boolean
}

// The account decides: only an account with no saved shell sees the offer. The local flag is a first-paint cache.
export function shouldShowOffer(i: OfferInputs): boolean {
  if (!i.available || i.locallyHidden || !i.accountLoaded) return false
  return i.accountShell === undefined && i.mode === 'classic'
}

export const viewModeQueryOptions = () =>
  queryOptions({
    queryKey: ['me', 'preferences', 'view-mode'] as const,
    queryFn: ({ signal }) => fetchViewModes(signal),
    staleTime: Infinity,
    gcTime: Infinity,
    retry: false,
  })

// ref: 1c26f8823990
