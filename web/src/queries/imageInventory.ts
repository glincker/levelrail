import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export type ImageRole = 'live' | 'rollback_target' | 'recent' | 'history'

export interface ImageAppUse {
  app: string
  role: ImageRole
  deploy_id?: string
  source?: string
  commit_sha?: string
  branch?: string
  at?: string
}

// Matches internal/imagelife's Entry.
export interface ImageEntry {
  id: string
  digest?: string
  tags: string[]
  size_bytes: number
  shared_bytes: number
  containers: number
  created_at: string
  apps: ImageAppUse[]
  protected: boolean
  protect_reason?: string
  unmanaged: boolean
  in_use: boolean
  removable: boolean
  removable_reason?: string
  blocked_reason?: string
}

export interface ImageInventory {
  node: string
  images: ImageEntry[]
  totals: {
    count: number
    size_bytes: number
    reclaimable_bytes: number
    protected_count: number
    unmanaged_unused_count: number
    unmanaged_unused_bytes: number
    app_images: number
    other_images: number
  }
  retention: { keep_per_app: number; min_age_hours: number }
  signatures: { mode: 'off' | 'enforce'; configured: boolean }
}

export type ImageVerifyStatus =
  'verified' | 'unsigned' | 'failed' | 'not_configured' | 'no_registry_digest'

export interface ImageVerifyResult {
  status: ImageVerifyStatus
  message: string
}

export const imageKeys = {
  all: ['image-inventory'] as const,
  list: (node: string) => ['image-inventory', 'list', node] as const,
}

async function json<T>(res: Response, what: string): Promise<T> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function imageInventoryQueryOptions(node: string) {
  return queryOptions({
    queryKey: imageKeys.list(node),
    queryFn: async ({ signal }) =>
      json<ImageInventory>(
        await fetch(`/api/v1/images?node=${encodeURIComponent(node)}`, {
          signal,
        }),
        'fetch images',
      ),
  })
}

export function useImageInventory(node: string) {
  return useQuery(imageInventoryQueryOptions(node))
}

export interface ImageSignaturePolicyResult {
  mode: 'off' | 'enforce'
  requested_mode: 'off' | 'enforce'
  key_configured: boolean
  key_fingerprint?: string
  ok: boolean
  issues: {
    code:
      | 'key_unreadable'
      | 'enforce_without_key'
      | 'key_without_enforcement'
      | 'sample_failed'
    message: string
  }[]
  sample?: ImageVerifyResult
}

export function useValidateSignaturePolicy() {
  return useMutation({
    meta: { errorToast: false },
    mutationFn: async (ref: string): Promise<ImageSignaturePolicyResult> =>
      json<ImageSignaturePolicyResult>(
        await fetch('/api/v1/images/signature-policy/validate', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(ref ? { ref } : {}),
        }),
        'validate signature policy',
      ),
  })
}

interface ImageRemoveResult {
  removed: string[]
  failed: { id: string; error: string }[]
}

// One image per call; the server re-checks it against a fresh inventory and
// reports a refusal in `failed`, which surfaces here as an error.
export function useRemoveImage(node: string) {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: async (id: string): Promise<ImageRemoveResult> => {
      const body = await json<ImageRemoveResult>(
        await fetch('/api/v1/images/remove', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ node, ids: [id] }),
        }),
        'remove image',
      )
      const failure = body.failed[0]
      if (failure) throw new Error(failure.error)
      return body
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: imageKeys.all }),
  })
}
