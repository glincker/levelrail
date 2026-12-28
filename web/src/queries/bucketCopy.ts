import { useMutation, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { bucketKeys } from './storageBuckets'

export interface BucketCopyIssue {
  key: string
  /** A fixed code such as too_large, never storage error text. */
  reason: string
}

export interface BucketCopyResponse {
  plan: { missing: number; different_size: number; same_size: number }
  report?: {
    copied: number
    verified: number
    bytes: number
    missing_count: number
    different_count: number
    missing: BucketCopyIssue[]
    different: BucketCopyIssue[]
    timed_out: boolean
    complete: boolean
  }
  warnings: ('metadata_not_copied' | 'target_public')[]
  plan_hash?: string
}

export interface BucketCopyRequest {
  to: string
  dry_run?: boolean
  overwrite?: boolean
  plan_hash?: string
}

export function useBucketCopy(bucketId: string) {
  const client = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (body: BucketCopyRequest) =>
      apiRequest<BucketCopyResponse>(
        `/api/v1/storage/buckets/${encodeURIComponent(bucketId)}/copy`,
        { method: 'POST', body, fallbackMessage: 'copy bucket' },
      ),
    onSettled: (_data, _error, body) =>
      body.dry_run
        ? undefined
        : client.invalidateQueries({ queryKey: bucketKeys.all }),
  })
}

// ref: 295f94bb4cf6
