// Fetchers and hooks for the asset bucket endpoints (internal/api/assets*.go, ADR 044).

import {
  infiniteQueryOptions,
  queryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { directUploadLimit } from '../lib/assetsFormat'
import type {
  AssetBucket,
  AssetList,
  AssetProbe,
  AssetUploadTicket,
  AssetUrls,
  AssetUsage,
  CreateAssetBucketInput,
  UpdateAssetBucketInput,
} from '../types/assets'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export const assetKeys = {
  all: ['assets'] as const,
  buckets: () => [...assetKeys.all, 'buckets'] as const,
  bucket: (id: string) => [...assetKeys.all, 'bucket', id] as const,
  list: (id: string) => [...assetKeys.all, 'list', id] as const,
  usage: (id: string, egress: number) =>
    [...assetKeys.all, 'usage', id, egress] as const,
}

const root = '/api/v1/assets/buckets'
const base = (id: string) => `${root}/${encodeURIComponent(id)}`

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
  return (await res.json().catch(() => ({}))) as T
}

function json(method: string, body: unknown): RequestInit {
  return {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  }
}

export function assetBucketsQueryOptions() {
  return queryOptions({
    queryKey: assetKeys.buckets(),
    queryFn: ({ signal }) =>
      request<AssetBucket[]>(
        root,
        { signal: readSignal(signal) },
        'list buckets',
      ),
  })
}

export function assetBucketQueryOptions(id: string) {
  return queryOptions({
    queryKey: assetKeys.bucket(id),
    queryFn: ({ signal }) =>
      request<AssetBucket>(
        base(id),
        { signal: readSignal(signal) },
        'load bucket',
      ),
  })
}

const LIST_PAGE_SIZE = 100

// The prefix is part of the key, so a new prefix starts again without a cursor.
export function assetListQueryOptions(id: string, prefix: string) {
  return infiniteQueryOptions({
    queryKey: [...assetKeys.list(id), prefix] as const,
    initialPageParam: '',
    queryFn: ({ signal, pageParam }) => {
      const params = new URLSearchParams({ limit: String(LIST_PAGE_SIZE) })
      if (prefix) params.set('prefix', prefix)
      if (pageParam) params.set('cursor', pageParam)
      return request<AssetList>(
        `${base(id)}/assets?${params.toString()}`,
        { signal: readSignal(signal) },
        'list',
      )
    },
    getNextPageParam: (last) => last.cursor || undefined,
  })
}

export function assetUsageQueryOptions(id: string, egressGb: number) {
  return queryOptions({
    queryKey: assetKeys.usage(id, egressGb),
    queryFn: ({ signal }) =>
      request<AssetUsage>(
        `${base(id)}/usage?egress_gb=${String(egressGb)}`,
        { signal: readSignal(signal) },
        'load usage',
      ),
  })
}

export function useAssetBuckets() {
  return useQuery(assetBucketsQueryOptions())
}

export function useAssetBucket(id: string) {
  return useQuery(assetBucketQueryOptions(id))
}

export function useAssetList(id: string, prefix: string) {
  return useInfiniteQuery(assetListQueryOptions(id, prefix))
}

export function useAssetUsage(id: string, egressGb: number) {
  return useQuery({
    ...assetUsageQueryOptions(id, egressGb),
    placeholderData: (previous) => previous,
  })
}

export function fetchAssetUrls(
  id: string,
  key: string,
  signal?: AbortSignal,
): Promise<AssetUrls> {
  return request<AssetUrls>(
    `${base(id)}/urls?key=${encodeURIComponent(key)}`,
    { signal: readSignal(signal) },
    'load urls',
  )
}

const URLS_STALE_MS = 5 * 60 * 1000

export function assetUrlsQueryOptions(id: string, key: string) {
  return queryOptions({
    queryKey: [...assetKeys.all, 'urls', id, key] as const,
    queryFn: ({ signal }) => fetchAssetUrls(id, key, signal),
    staleTime: URLS_STALE_MS,
  })
}

export function useCreateAssetBucket() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (input: CreateAssetBucketInput) =>
      request<AssetBucket>(root, json('POST', input), 'connect bucket'),
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: assetKeys.buckets() }),
  })
}

export function useUpdateAssetBucket(id: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (input: UpdateAssetBucketInput) =>
      request<AssetBucket>(base(id), json('PATCH', input), 'save bucket'),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: assetKeys.all }),
  })
}

export function useDeleteAssetBucket() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (id: string) =>
      request<unknown>(base(id), { method: 'DELETE' }, 'disconnect bucket'),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: assetKeys.all }),
  })
}

export function useDeleteAsset(id: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (key: string) =>
      request<unknown>(
        `${base(id)}/objects?key=${encodeURIComponent(key)}`,
        { method: 'DELETE' },
        'delete asset',
      ),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: assetKeys.all }),
  })
}

export function useProbeAssetBucket(id: string) {
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (fixCors: boolean) =>
      request<AssetProbe>(
        `${base(id)}/probe`,
        json('POST', fixCors ? { fix_cors: true } : {}),
        'probe bucket',
      ),
  })
}

export interface UploadRequest {
  bucketId: string
  file: File
  key: string
  onProgress: (fraction: number) => void
}

function putWithProgress(
  method: string,
  url: string,
  headers: Record<string, string>,
  file: File,
  onProgress: (fraction: number) => void,
): Promise<void> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open(method, url)
    for (const [name, value] of Object.entries(headers)) {
      xhr.setRequestHeader(name, value)
    }
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && e.total > 0) onProgress(e.loaded / e.total)
    }
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        resolve()
        return
      }
      reject(new ApiError(xhr.status, `upload failed: ${String(xhr.status)}`))
    }
    xhr.onerror = () => {
      reject(new ApiError(0, 'upload failed: network or CORS error'))
    }
    xhr.send(file)
  })
}

// Small files go through the API (PUT /objects). Larger ones get a signed URL so bytes never cross the control plane.
export async function uploadAsset({
  bucketId,
  file,
  key,
  onProgress,
}: UploadRequest): Promise<void> {
  const contentType = file.type || 'application/octet-stream'
  if (file.size <= directUploadLimit()) {
    await putWithProgress(
      'PUT',
      `${base(bucketId)}/objects?key=${encodeURIComponent(key)}`,
      { 'Content-Type': contentType },
      file,
      onProgress,
    )
    return
  }
  const ticket = await request<AssetUploadTicket>(
    `${base(bucketId)}/uploads`,
    json('POST', { key, content_type: contentType, size: file.size }),
    'start upload',
  )
  await putWithProgress(
    ticket.method,
    ticket.url,
    ticket.headers,
    file,
    onProgress,
  )
  await request<unknown>(
    `${base(bucketId)}/uploads/confirm`,
    json('POST', { key }),
    'confirm upload',
  )
}

export function useUploadAsset() {
  return useApiMutation({
    fn: uploadAsset,
    invalidate: [assetKeys.all],
  })
}
