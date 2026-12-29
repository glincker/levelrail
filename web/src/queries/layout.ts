import { queryOptions } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import type { LayoutDoc } from '../lib/usage/layoutDoc'
import { readSignal } from '../lib/apiRequest'

const ENDPOINT = '/api/v1/me/preferences/layout'

/** available is false when the server has no store or refuses the caller. */
export type ServerLayout =
  { available: false } | { available: true; layout: LayoutDoc | null }

export async function fetchLayout(signal?: AbortSignal): Promise<ServerLayout> {
  const res = await fetch(ENDPOINT, {
    cache: 'no-store',
    signal: readSignal(signal),
  })
  if (res.status === 404 || res.status === 403 || res.status === 501) {
    return { available: false }
  }
  if (!res.ok) {
    throw new ApiError(res.status, `layout sync failed: ${String(res.status)}`)
  }
  const body = (await res.json()) as { layout?: LayoutDoc | null } | null
  return {
    available: true,
    layout: body?.layout?.v === 1 ? body.layout : null,
  }
}

export async function putLayout(layout: LayoutDoc): Promise<void> {
  const res = await fetch(ENDPOINT, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(layout),
    keepalive: true,
  })
  if (!res.ok) {
    throw new ApiError(res.status, `layout sync failed: ${String(res.status)}`)
  }
}

export const layoutQueryOptions = () =>
  queryOptions({
    queryKey: ['me', 'preferences', 'layout'] as const,
    queryFn: ({ signal }) => fetchLayout(signal),
    staleTime: Infinity,
    gcTime: Infinity,
    retry: false,
  })

// ref: bf43c285abed
