// Own profile photo: raw-body PUT/DELETE /api/v1/account/avatar (internal/api/profile_images.go).

import { useQuery } from '@tanstack/react-query'
import { readAvatarStyle } from '../lib/generatedAvatar'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { postImageImport, putImage } from './organizationProfile'
import { useApiMutation } from './useApiMutation'
import { sessionKeys, sessionQueryOptions } from './security'

export const ACCOUNT_AVATAR_MAX_BYTES = Number(
  import.meta.env.VITE_ACCOUNT_AVATAR_MAX_BYTES ?? 262144,
)

// Refetched after every upload or removal; the new timestamp makes every UserAvatar reload the photo.
export const selfAvatarVersionKey = ['account', 'avatar-version'] as const

const PATH = '/api/v1/account/avatar'

// The server's own version when it sends one; older servers get a timestamp after each change.
export function useSelfAvatarVersion(): number | string {
  const changedAt = useQuery({
    queryKey: selfAvatarVersionKey,
    queryFn: () => Date.now(),
    initialData: 0,
    staleTime: Infinity,
  }).data
  const stored = useQuery(sessionQueryOptions()).data?.avatar_version
  return stored || changedAt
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

// Read only: designs are now saved to the account as a photo, this is what older versions kept in the browser.
export function useSelfAvatarStyle(username: string) {
  const { data } = useQuery({
    queryKey: ['account', 'avatar-style', username],
    queryFn: () => readAvatarStyle(username),
    initialData: () => readAvatarStyle(username),
    staleTime: Infinity,
  })
  return [data ?? null] as const
}
