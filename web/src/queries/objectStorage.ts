// Built-in object storage settings and key rotation (internal/api/object_storage.go).

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pollMs } from '../lib/pollTier'
import type {
  ObjectStorageSettings,
  StorageBucket,
} from '../types/storageBuckets'
import { bucketKeys } from './storageBuckets'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

const SETTINGS_URL = '/api/v1/settings/object-storage'

export const objectStorageKeys = {
  settings: ['object-storage-settings'] as const,
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `object storage failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useObjectStorageSettings() {
  return useQuery({
    queryKey: objectStorageKeys.settings,
    queryFn: ({ signal }) =>
      request<ObjectStorageSettings>(SETTINGS_URL, {
        signal: readSignal(signal),
      }),
    retry: false,
    refetchInterval: (query) =>
      query.state.data?.enabled && query.state.data.status !== 'running'
        ? pollMs('active')
        : false,
  })
}

export function useSetObjectStorageEnabled() {
  return useApiMutation<ObjectStorageSettings, boolean>({
    fn: (enabled) =>
      request<ObjectStorageSettings>(SETTINGS_URL, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ enabled }),
      }),
    invalidate: [objectStorageKeys.settings, bucketKeys.all],
  })
}

export function useRotateBucketKey() {
  return useApiMutation<StorageBucket, string>({
    fn: (id) =>
      request<StorageBucket>(
        `/api/v1/storage/buckets/${encodeURIComponent(id)}/rotate-key`,
        { method: 'POST' },
      ),
    invalidate: [bucketKeys.all],
  })
}

// ref: 17a6230f92db
