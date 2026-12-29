// /api/v1/settings/previews/domain (internal/api/preview_domain_*.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

export type PreviewCertState = 'ok' | 'failing' | 'unknown' | 'not_applicable'
export type PreviewCheckStatus = 'ok' | 'failed' | 'skipped'
export type PreviewNameStyle = 'pr' | 'branch' | 'readable'

export interface PreviewDomainStatus {
  domain: string
  enabled: boolean
  zone_found: boolean
  zone?: string
  provider?: string
  wildcard_record: boolean
  record_value?: string
  certificate: PreviewCertState
  private_target: boolean
  private_ip_mode?: 'warn' | 'block'
  next_actions: string[]
  next_steps?: PreviewNextStep[]
}

export interface PreviewNextStep {
  id: string
  action: string
}

export interface PreviewCheckStep {
  id: string
  status: PreviewCheckStatus
  reason: string
  next_action?: string
}

export interface PreviewDomainCheck {
  domain: string
  provider?: string
  zone?: string
  ok: boolean
  steps: PreviewCheckStep[]
  zones_seen?: string[]
  warnings?: string[]
  leftover_probe?: string
}

export interface PreviewDnsRecord {
  name: string
  type: string
  value: string
  ttl_seconds: number
}

export interface PreviewDnsResult {
  domain: string
  dns: string
  planned?: string
  provider?: string
  zone?: string
  record?: PreviewDnsRecord
  replaced?: PreviewDnsRecord[]
  message?: string
}

export interface PreviewDomainSetup {
  dry_run: boolean
  enabled: boolean
  domain: string
  zone?: string
  dns: PreviewDnsResult
}

// Setup answers 409 (conflict) and 422/502 with the plan in the body, so the
// caller gets the status and the plan instead of a thrown error.
export interface PreviewSetupOutcome {
  status: number
  body: PreviewDomainSetup
}

export interface PreviewDomainSetupInput {
  domain: string
  confirm: boolean
  replace: boolean
}

const BASE = '/api/v1/settings/previews/domain'

export const previewDomainKeys = {
  all: ['preview-domain'] as const,
  status: () => [...previewDomainKeys.all, 'status'] as const,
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

function post(body: unknown): RequestInit {
  return {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  }
}

export function previewDomainStatusQueryOptions() {
  return queryOptions({
    queryKey: previewDomainKeys.status(),
    queryFn: async ({ signal }) =>
      readJSON<PreviewDomainStatus>(
        await fetch(`${BASE}/status`, { signal: readSignal(signal) }),
        'fetch preview domain status',
      ),
    staleTime: 10_000,
    retry: false,
  })
}

// Polls while a domain is on and its certificate is not yet ok.
export function usePreviewDomainStatus(refetchMs: number) {
  return useQuery({
    ...previewDomainStatusQueryOptions(),
    refetchInterval: (q) => {
      const d = q.state.data
      return d?.enabled && d.certificate !== 'ok' ? refetchMs : false
    },
  })
}

export function useCheckPreviewDomain() {
  return useApiMutation<PreviewDomainCheck, string>({
    meta: { errorToast: false },
    invalidate: [],
    fn: async (domain) =>
      readJSON<PreviewDomainCheck>(
        await fetch(`${BASE}/check`, post({ domain })),
        'preview domain check',
      ),
  })
}

export function usePreviewDomainSetup() {
  return useApiMutation<PreviewSetupOutcome, PreviewDomainSetupInput>({
    meta: { errorToast: false },
    invalidate: (input) => (input.confirm ? [previewDomainKeys.all] : []),
    fn: async (input) => {
      const res = await fetch(`${BASE}/setup`, post(input))
      if ([200, 409, 422, 502].includes(res.status)) {
        const body = (await res.json()) as PreviewDomainSetup
        if (body && typeof body === 'object' && 'dns' in body) {
          return { status: res.status, body }
        }
      }
      throw new ApiError(
        res.status,
        await readErrorMessage(
          res,
          `preview domain setup failed: ${res.status}`,
        ),
      )
    },
  })
}

export function useDisablePreviewDomain() {
  return useApiMutation<{ disabled: boolean; domain?: string }>({
    meta: { errorToast: false },
    invalidate: [previewDomainKeys.all],
    fn: async () =>
      readJSON<{ disabled: boolean; domain?: string }>(
        await fetch(BASE, { method: 'DELETE' }),
        'disable preview domain',
      ),
  })
}
