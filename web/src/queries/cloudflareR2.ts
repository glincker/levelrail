// Matches /api/v1/cloudflare/r2. Every wire shape of the R2 tab lives here.

import { useQuery } from '@tanstack/react-query'
import { cfRequest, hasCode, isCfUnavailable } from './cloudflareApi'
import type { StepUpNeed } from './cloudflareDnsEditor'
import { useApiMutation } from './useApiMutation'

export type R2Source = 'ok' | 'unavailable' | 'forbidden' | 'not_connected'

export interface R2CustomDomain {
  domain: string
  zone_id: string
  enabled: boolean
}

export interface R2Public {
  r2_dev: boolean
  domains: R2CustomDomain[]
}

export interface R2BackupTarget {
  id: string
  name: string
}

export interface R2Bucket {
  name: string
  location: string
  storage_class: string
  created_at: string
  objects: number | null
  bytes: number | null
  public: R2Public
  backup_targets: R2BackupTarget[]
}

export interface R2List {
  buckets: R2Bucket[]
  sources: { cloudflare: R2Source }
}

// Dry runs answer with a plan; critical ones also say a step-up is needed.
export interface R2Plan {
  plan: Record<string, unknown>
  critical?: boolean
  step_up?: StepUpNeed
  objects?: number
}

export interface CreateBucketInput {
  name: string
  location?: string
  storage_class?: string
  dry_run: boolean
}

export interface PublicInput {
  r2_dev: boolean
  domain?: R2CustomDomain
  dry_run: boolean
}

export interface BackupTargetInput {
  name: string
  access_key_id: string
  secret_access_key: string
  encrypt_dumps?: boolean
  dry_run: boolean
}

export const r2Key = ['cloudflare', 'r2'] as const
const BASE = '/api/v1/cloudflare/r2/buckets'
const one = (name: string) => `${BASE}/${encodeURIComponent(name)}`

export const isR2Unavailable = isCfUnavailable
export const isMissingGrant = (e: unknown) => hasCode(e, 'missing_grant')
export const isBucketNotEmpty = (e: unknown) => hasCode(e, 'bucket_not_empty')
export const isBucketInUse = (e: unknown) => hasCode(e, 'bucket_in_use')

export function useR2Buckets() {
  return useQuery({
    queryKey: r2Key,
    queryFn: ({ signal }) =>
      cfRequest<R2List>(BASE, {
        signal,
        fallbackMessage: 'Could not load R2 buckets',
      }),
    retry: false,
  })
}

export function useCreateBucket() {
  return useApiMutation<R2Plan | { bucket: R2Bucket }, CreateBucketInput>({
    meta: { errorToast: false },
    fn: (body) =>
      cfRequest(BASE, {
        method: 'POST',
        body,
        fallbackMessage: 'Could not create the bucket',
      }),
    invalidate: (v) => (v.dry_run ? [] : [[...r2Key]]),
  })
}

export function previewDeleteBucket(
  name: string,
  force: boolean,
): Promise<R2Plan> {
  return cfRequest<R2Plan>(
    `${one(name)}?dry_run=true${force ? '&force=true' : ''}`,
    { method: 'DELETE', fallbackMessage: 'Could not preview the delete' },
  )
}

export function useDeleteBucket() {
  return useApiMutation<unknown, { name: string; force: boolean }>({
    meta: { errorToast: false },
    fn: ({ name, force }) =>
      cfRequest(`${one(name)}${force ? '?force=true' : ''}`, {
        method: 'DELETE',
        fallbackMessage: 'Could not delete the bucket',
      }),
    invalidate: [[...r2Key]],
  })
}

export function useSetPublic() {
  return useApiMutation<
    R2Plan | { bucket: R2Bucket },
    PublicInput & { name: string }
  >({
    meta: { errorToast: false },
    fn: ({ name, ...body }) =>
      cfRequest(`${one(name)}/public`, {
        method: 'PUT',
        body,
        fallbackMessage: 'Could not change public access',
      }),
    invalidate: (v) => (v.dry_run ? [] : [[...r2Key]]),
  })
}

export function useBackupTarget() {
  return useApiMutation<
    R2Plan | { target: R2BackupTarget },
    BackupTargetInput & { bucket: string }
  >({
    meta: { errorToast: false },
    fn: ({ bucket, ...body }) =>
      cfRequest(`${one(bucket)}/backup-target`, {
        method: 'POST',
        body,
        fallbackMessage: 'Could not create the backup target',
      }),
    invalidate: (v) => (v.dry_run ? [] : [[...r2Key], ['backup-targets']]),
    // Keys must not linger in the mutation cache.
    gcTime: 0,
  })
}

// ref: ea560cb99f6a
