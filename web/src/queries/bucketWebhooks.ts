// Bucket object event webhooks (internal/api/storage_bucket_webhooks.go).

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

export const BUCKET_EVENTS = ['object.created', 'object.deleted'] as const
export type BucketEvent = (typeof BUCKET_EVENTS)[number]

export interface BucketWebhook {
  id: string
  url: string
  events: string[]
  prefix: string
  created_at: string
}

export interface BucketWebhookCreated extends BucketWebhook {
  signing_secret: string
}

export interface BucketWebhookDelivery {
  id: string
  event_id: string
  event_type: string
  state: string
  attempts: number
  status_code: number
  last_error?: string
  created_at: string
  delivered_at?: string
}

export interface CreateBucketWebhookInput {
  url: string
  events: string[]
  prefix: string
}

export const bucketWebhookKeys = {
  list: (bucketId: string) => ['bucket-webhooks', bucketId] as const,
  deliveries: (bucketId: string, id: string) =>
    ['bucket-webhooks', bucketId, id, 'deliveries'] as const,
}

const base = (bucketId: string) =>
  `/api/v1/storage/buckets/${encodeURIComponent(bucketId)}/webhooks`

async function parse<T>(res: Response, what: string): Promise<T> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

export function useBucketWebhooks(bucketId: string) {
  return useQuery({
    queryKey: bucketWebhookKeys.list(bucketId),
    retry: false,
    queryFn: async ({ signal }) =>
      parse<BucketWebhook[]>(
        await fetch(base(bucketId), { signal }),
        'load webhooks',
      ),
  })
}

export function useBucketWebhookDeliveries(
  bucketId: string,
  id: string,
  enabled: boolean,
) {
  return useQuery({
    queryKey: bucketWebhookKeys.deliveries(bucketId, id),
    enabled,
    retry: false,
    queryFn: async ({ signal }) =>
      parse<BucketWebhookDelivery[]>(
        await fetch(`${base(bucketId)}/${encodeURIComponent(id)}/deliveries`, {
          signal,
        }),
        'load deliveries',
      ),
  })
}

export function useCreateBucketWebhook(bucketId: string) {
  return useApiMutation<BucketWebhookCreated, CreateBucketWebhookInput>({
    meta: { errorToast: false },
    invalidate: [bucketWebhookKeys.list(bucketId)],
    fn: async (input) =>
      parse<BucketWebhookCreated>(
        await fetch(base(bucketId), {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(input),
        }),
        'create webhook',
      ),
  })
}

export function useDeleteBucketWebhook(bucketId: string) {
  return useApiMutation<void, string>({
    meta: { errorToast: false },
    invalidate: [bucketWebhookKeys.list(bucketId)],
    fn: async (id) =>
      parse<void>(
        await fetch(`${base(bucketId)}/${encodeURIComponent(id)}`, {
          method: 'DELETE',
        }),
        'delete webhook',
      ),
  })
}

// ref: 9faad4e13e6f
