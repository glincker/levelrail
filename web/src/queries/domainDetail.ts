// GET /api/v1/domains/{hostname}: one aggregated read for the detail page.
import { useEffect, useState } from 'react'
import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { DomainDetail } from '../types/domainDetail'

export const domainDetailKeys = {
  one: (hostname: string) => ['domain-detail', hostname] as const,
}

const POLL_MS = Number(import.meta.env.VITE_DOMAIN_DETAIL_POLL_MS || 3000)
export const DOMAIN_DETAIL_MAX_POLLS = Number(
  import.meta.env.VITE_DOMAIN_DETAIL_MAX_POLLS || 5,
)

// A 404 with pending:true means the first sync is still running, not "gone".
export class DomainNotFoundError extends ApiError {
  readonly pending: boolean
  constructor(pending: boolean) {
    super(404, 'domain_not_found')
    this.pending = pending
  }
}

export async function fetchDomainDetail(
  hostname: string,
  signal?: AbortSignal,
): Promise<DomainDetail> {
  const res = await fetch(`/api/v1/domains/${encodeURIComponent(hostname)}`, {
    signal,
  })
  if (res.status === 404) {
    const body = (await res.json().catch(() => null)) as {
      pending?: boolean
    } | null
    throw new DomainNotFoundError(body?.pending === true)
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch domain failed: ${res.status}`),
    )
  }
  return (await res.json()) as DomainDetail
}

export const DOMAIN_PENDING_TIMEOUT_MS = POLL_MS * (DOMAIN_DETAIL_MAX_POLLS + 1)

/** True once `active` has lasted `ms`; a new `token` starts the wait again. */
export function useStalled(active: boolean, ms: number, token = 0): boolean {
  const [fired, setFired] = useState<number | null>(null)
  useEffect(() => {
    if (!active) return
    const timer = setTimeout(() => setFired(token), ms)
    return () => {
      clearTimeout(timer)
      setFired(null)
    }
  }, [active, ms, token])
  return active && fired === token
}

// Health is null until the first probe lands, so keep refreshing briefly then.
export function needsRefresh(d: DomainDetail | undefined): boolean {
  if (!d) return false
  return d.meta.pending || d.health === null || d.health.reachable === null
}

export function domainDetailQueryOptions(hostname: string) {
  return queryOptions<DomainDetail, Error>({
    queryKey: domainDetailKeys.one(hostname),
    queryFn: ({ signal }) => fetchDomainDetail(hostname, signal),
    retry: (count, err) =>
      err instanceof DomainNotFoundError &&
      err.pending &&
      count < DOMAIN_DETAIL_MAX_POLLS,
    retryDelay: POLL_MS,
    refetchInterval: (q) =>
      needsRefresh(q.state.data) &&
      q.state.dataUpdateCount < DOMAIN_DETAIL_MAX_POLLS
        ? POLL_MS
        : false,
  })
}

// ref: e3666d7f1b50
