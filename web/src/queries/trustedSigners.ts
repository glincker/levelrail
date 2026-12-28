import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { runtimeSettingsKeys } from './runtimeSettings'
import { useApiMutation } from './useApiMutation'
import { methodSignal } from '../lib/apiRequest'

export interface TrustedSigner {
  label: string
  kind: 'key' | 'keyless'
  fingerprint?: string
  issuer?: string
  subject?: string
}

export interface TrustedSignerAdd {
  public_key_pem?: string
  issuer?: string
  subject?: string
}

export interface TrustedSignerTest {
  image: string
  verdict: string
  signer?: string
  reason?: string
  digest?: string
}

const BASE = '/api/v1/deploy-policies/signers'

export const trustedSignerKeys = { all: ['trusted-signers'] as const }

async function request<T>(
  method: string,
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const res = await fetch(path, {
    method,
    headers:
      body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
    signal: methodSignal(method, signal),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${method} ${path} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function trustedSignersQueryOptions() {
  return queryOptions({
    queryKey: trustedSignerKeys.all,
    queryFn: ({ signal }) =>
      request<{ signers: TrustedSigner[] }>('GET', BASE, undefined, signal),
    retry: false,
  })
}

const invalidate = [trustedSignerKeys.all, runtimeSettingsKeys.all]

export function useAddTrustedSigner() {
  return useApiMutation({
    fn: (v: TrustedSignerAdd) =>
      request<{ signers: TrustedSigner[] }>('POST', BASE, v),
    invalidate,
  })
}

export function useRemoveTrustedSigner() {
  return useApiMutation({
    fn: (label: string) =>
      request<{ signers: TrustedSigner[] }>(
        'DELETE',
        `${BASE}?label=${encodeURIComponent(label)}`,
      ),
    invalidate,
  })
}

export function useTestTrustedSigners() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (image: string) =>
      request<TrustedSignerTest>('POST', `${BASE}/test`, { image }),
    invalidate: [],
  })
}

// ref: f648b255715b
