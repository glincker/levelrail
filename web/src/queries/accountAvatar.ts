// Own profile photo: raw-body PUT/DELETE /api/v1/account/avatar (internal/api/profile_images.go).

import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  readAvatarStyle,
  writeAvatarStyle,
  type AvatarStyle,
} from '../lib/generatedAvatar'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { postImageImport, putImage } from './organizationProfile'
import { useApiMutation } from './useApiMutation'
import { sessionKeys } from './security'

export const ACCOUNT_AVATAR_MAX_BYTES = Number(
  import.meta.env.VITE_ACCOUNT_AVATAR_MAX_BYTES ?? 262144,
)

// Refetched after every upload or removal; the new timestamp makes every UserAvatar reload the photo.
export const selfAvatarVersionKey = ['account', 'avatar-version'] as const

const PATH = '/api/v1/account/avatar'

export function useSelfAvatarVersion(): number {
  return useQuery({
    queryKey: selfAvatarVersionKey,
    queryFn: () => Date.now(),
    initialData: 0,
    staleTime: Infinity,
  }).data
}

export function useUploadMyAvatar() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: ({
      file,
      onProgress,
    }: {
      file: Blob
      onProgress?: (fraction: number) => void
    }) => putImage(PATH, file, onProgress),
    invalidate: [selfAvatarVersionKey, sessionKeys.current()],
  })
}

export function useRemoveMyAvatar() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async () => {
      const res = await fetch(PATH, { method: 'DELETE' })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `remove photo failed: ${res.status}`),
        )
      }
    },
    invalidate: [selfAvatarVersionKey, sessionKeys.current()],
  })
}

export function useImportMyAvatar() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (url: string) => postImageImport(`${PATH}/import`, url),
    invalidate: [selfAvatarVersionKey, sessionKeys.current()],
  })
}

// The generated style has no API field, so it is kept per user in localStorage and mirrored in the cache.
export function useSelfAvatarStyle(username: string) {
  const qc = useQueryClient()
  const key = ['account', 'avatar-style', username] as const
  const { data } = useQuery({
    queryKey: key,
    queryFn: () => readAvatarStyle(username),
    initialData: () => readAvatarStyle(username),
    staleTime: Infinity,
  })
  const set = (style: AvatarStyle) => {
    writeAvatarStyle(username, style)
    qc.setQueryData(key, style)
  }
  return [data ?? null, set] as const
}

// Resolves which source is shown: an uploaded photo is the only one the client can confirm.
export function useSelfHasUploadedPhoto(version: number) {
  return useQuery({
    queryKey: ['account', 'avatar-present', version],
    queryFn: async () => (await fetch(PATH, { cache: 'no-store' })).ok,
    staleTime: Infinity,
  }).data
}
