// Reach mode of a domain, the on-click outside port check and router values.

import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { DEDUPE_STALE_MS } from '../lib/queryStale'
import { domainKeys } from './domains'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export type ReachMode =
  'direct' | 'tunnel' | 'tailnet' | 'dns01' | 'undetermined' | 'not_applicable'

export type ReachChoice = 'auto' | 'direct' | 'tunnel' | 'tailnet' | 'dns01'

export interface ReachInput {
  mode: ReachChoice
  confirm: boolean
}

export interface ReachCheck {
  configured: boolean
  ports: {
    port: number
    result: 'reachable' | 'unreachable' | 'unknown' | 'not_checked'
  }[]
  error?: string
  checked_at: string
}

export interface ForwardingRow {
  name: 'web' | 'secure_web'
  protocol: string
  external_port: number
  internal_address?: string
  internal_port: number
}

export interface Forwarding {
  rows: ForwardingRow[]
  address_source?: 'setting' | 'detected'
  dsm?: boolean
}

async function readJSON<T>(res: Response, what: string): Promise<T> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function forwardingQueryOptions() {
  return queryOptions({
    queryKey: ['ingress-forwarding'] as const,
    queryFn: async ({ signal }) =>
      readJSON<Forwarding>(
        await fetch('/api/v1/ingress/forwarding', {
          signal: readSignal(signal),
        }),
        'fetch forwarding values',
      ),
    staleTime: DEDUPE_STALE_MS,
    retry: false,
  })
}

export function zoneLookupQueryOptions(domain: string) {
  return queryOptions({
    queryKey: ['dns-zone-lookup', domain] as const,
    queryFn: async ({ signal }) =>
      readJSON<{ found: boolean; zones?: string[] }>(
        await fetch(`/api/v1/dns/zone?domain=${encodeURIComponent(domain)}`, {
          signal: readSignal(signal),
        }),
        'look up zone',
      ),
    staleTime: DEDUPE_STALE_MS,
    retry: false,
  })
}

export function useSetDomainReach(domain: string) {
  return useApiMutation<{ applied: boolean }, ReachInput>({
    meta: { errorToast: false },
    fn: async (body) =>
      readJSON<{ applied: boolean }>(
        await fetch(
          `/api/v1/domains/reach?domain=${encodeURIComponent(domain)}`,
          {
            method: 'PUT',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body),
          },
        ),
        'set reach mode',
      ),
    invalidate: [domainKeys.all],
  })
}

export function useReachCheck() {
  return useApiMutation<ReachCheck>({
    meta: { errorToast: false },
    fn: async () =>
      readJSON<ReachCheck>(
        await fetch('/api/v1/ingress/reach-check', { method: 'POST' }),
        'check from the internet',
      ),
    invalidate: [],
  })
}

// ref: 0216e3ed1245
