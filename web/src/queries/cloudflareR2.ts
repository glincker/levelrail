// Matches /api/v1/cloudflare/r2. Every wire shape of the R2 tab lives here.

import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { cfRequest, hasCode, isCfUnavailable } from './cloudflareApi'
import type { StepUpNeed } from './cloudflareDnsEditor'
import { storageKeys } from './storage'
import { useApiMutation } from './useApiMutation'
import { cfCache } from './cloudflareQueryOptions'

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

export interface R2DomainPlan {
  domain: string
  zone_id: string
  action: 'add' | 'enable' | 'disable' | 'remove'
  dns_record?: { type: string; name: string; content: string } | null
}

// Each dry run fills only the part that matches its operation.
export interface R2PlanBody {
  create?: { name: string; location?: string; storage_class: string }
  delete?: { bucket: string; objects: number; bytes: number }
  backup_targets?: R2BackupTarget[]
  bucket?: string
  r2_dev?: { from: boolean; to: boolean }
  domain?: R2DomainPlan | null
  target?: {
    name: string
    provider: string
    endpoint: string
    region: string
    bucket: string
    encrypt_dumps: boolean
  }
  connection_test?: string
}

// Critical dry runs also say a step-up is needed.
export interface R2Plan {
  plan: R2PlanBody
  critical?: boolean
  step_up?: StepUpNeed
  connection_test?: string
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
  // Both empty or absent means the server mints a bucket scoped token.
  access_key_id?: string
  secret_access_key?: string
  encrypt_dumps?: boolean
  create_bucket?: boolean
  dry_run: boolean
}

export interface StorageDestinationInput {
  bucket: string
  name: string
  create_bucket?: boolean
  dry_run: boolean
}

export interface R2StorageCreated {
  destination: { id: string; name: string }
  test: { ok: boolean; message?: string }
}

export const r2Key = ['cloudflare', 'r2'] as const
const BASE = '/api/v1/cloudflare/r2/buckets'
const one = (name: string) => `${BASE}/${encodeURIComponent(name)}`

export const isR2Unavailable = isCfUnavailable
export const isMissingGrant = (e: unknown) => hasCode(e, 'missing_grant')
export const isBucketNotEmpty = (e: unknown) => hasCode(e, 'bucket_not_empty')
export const isForbidden = (e: unknown) => hasCode(e, 'forbidden')
export const isNotFoundCode = (e: unknown) =>
  hasCode(e, 'not_found') || (e instanceof ApiError && e.status === 404)
export const isServerError = (e: unknown) =>
  e instanceof ApiError && e.status >= 500
export const isBucketInUse = (e: unknown) => hasCode(e, 'bucket_in_use')

export function useR2Buckets() {
  return useQuery({
    ...cfCache('slow'),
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

// The server mints the bucket keys, so none are sent.
export function useStorageDestination() {
  return useApiMutation<R2Plan | R2StorageCreated, StorageDestinationInput>({
    meta: { errorToast: false },
    fn: ({ bucket, ...body }) =>
      cfRequest(`${one(bucket)}/storage-destination`, {
        method: 'POST',
        body,
        fallbackMessage: 'Could not add the storage destination',
      }),
    invalidate: (v) =>
      v.dry_run
        ? []
        : [[...r2Key], ['backup-targets'], [...storageKeys.destinations()]],
  })
}

// ref: ea560cb99f6a
