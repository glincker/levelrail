// Fetchers and hooks for bucket expiry rules (internal/api/storage_bucket_lifecycle.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { BucketObject, BucketObjectsPage } from '../types/storageBuckets'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface BucketExpiryRule {
  id: string
  prefix: string
  expire_after_days: number
  enabled: boolean
  last_deleted?: number
  last_error?: string
  last_ran_at?: string
}

export interface BucketExpiryRules {
  rules: BucketExpiryRule[] | null
  max_rules: number
}

const PREVIEW_MAX_PAGES = 20
const PREVIEW_MAX_MATCHES = 100
const DAY_MS = 24 * 60 * 60 * 1000

const bucketUrl = (id: string) =>
  `/api/v1/storage/buckets/${encodeURIComponent(id)}`

async function request<T>(
  url: string,
  init: RequestInit | undefined,
  what: string,
): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as T
}

const lifecycleKey = (id: string) => ['bucket-lifecycle', id] as const

export function bucketExpiryRulesQueryOptions(id: string) {
  return queryOptions({
    queryKey: lifecycleKey(id),
    queryFn: ({ signal }) =>
      request<BucketExpiryRules>(
        `${bucketUrl(id)}/lifecycle`,
        { signal: readSignal(signal) },
        'load expiry rules',
      ),
  })
}

export function useBucketExpiryRules(id: string) {
  return useQuery(bucketExpiryRulesQueryOptions(id))
}

export function useSaveBucketExpiryRules(id: string) {
  return useApiMutation<BucketExpiryRules, BucketExpiryRule[]>({
    fn: (rules) =>
      request<BucketExpiryRules>(
        `${bucketUrl(id)}/lifecycle`,
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            rules: rules.map((r) => ({
              id: r.id,
              prefix: r.prefix,
              expire_after_days: r.expire_after_days,
              enabled: r.enabled,
            })),
          }),
        },
        'save expiry rules',
      ),
    invalidate: [lifecycleKey(id)],
  })
}

export interface ExpiryPreview {
  matches: BucketObject[]
  truncated: boolean
}

// The server dry run reads saved rules only, so drafts are matched here to preview before saving.
async function previewExpiry(
  id: string,
  rules: { prefix: string; expire_after_days: number }[],
): Promise<ExpiryPreview> {
  const found = new Map<string, BucketObject>()
  let truncated = false
  const now = Date.now()
  for (const rule of rules) {
    const cutoff = now - rule.expire_after_days * DAY_MS
    let token = ''
    let pages = 0
    do {
      const page = await request<BucketObjectsPage>(
        `${bucketUrl(id)}/objects?prefix=${encodeURIComponent(rule.prefix)}&token=${encodeURIComponent(token)}`,
        undefined,
        'list files',
      )
      for (const o of page.objects ?? []) {
        if (Date.parse(o.last_modified) > cutoff || found.has(o.key)) continue
        if (found.size >= PREVIEW_MAX_MATCHES) truncated = true
        else found.set(o.key, o)
      }
      token = page.next ?? ''
      pages += 1
    } while (token && !truncated && pages < PREVIEW_MAX_PAGES)
    if (token) truncated = true
  }
  return { matches: [...found.values()], truncated }
}

export function usePreviewBucketExpiry(id: string) {
  return useApiMutation<
    ExpiryPreview,
    { prefix: string; expire_after_days: number }[],
    ApiError
  >({ fn: (rules) => previewExpiry(id, rules), invalidate: [] })
}

// ref: ab66684f3816
