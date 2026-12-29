import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface UnfinishedUpload {
  key: string
  upload_id: string
  started: string
  last_activity: string
  bytes: number
  size_known: boolean
  old_enough: boolean
}

export interface BucketUnfinished {
  supported: boolean
  uploads: UnfinishedUpload[]
  bytes: number
  truncated: boolean
  min_age_seconds: number
}

export interface UnfinishedRemoval {
  removed: number
  results: {
    key: string
    upload_id: string
    result: 'removed' | 'skipped' | 'failed'
    reason?: string
  }[]
}

function base(bucketId: string): string {
  return `/api/v1/storage/buckets/${encodeURIComponent(bucketId)}/unfinished`
}

async function readJson<T>(res: Response): Promise<T> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useBucketUnfinished(bucketId: string) {
  return useQuery({
    queryKey: ['bucket-unfinished', bucketId],
    queryFn: async ({ signal }) =>
      readJson<BucketUnfinished>(
        await fetch(base(bucketId), { signal: readSignal(signal) }),
      ),
  })
}

export function useRemoveBucketUnfinished(bucketId: string) {
  return useApiMutation({
    fn: async (uploads: UnfinishedUpload[]) =>
      readJson<UnfinishedRemoval>(
        await fetch(`${base(bucketId)}/remove`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            uploads: uploads.map(({ key, upload_id }) => ({ key, upload_id })),
          }),
        }),
      ),
    invalidate: [['bucket-unfinished', bucketId]],
    invalidateOnError: [['bucket-unfinished', bucketId]],
  })
}

// ref: 3fcef250d248
