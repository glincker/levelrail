import { ApiError, readErrorMessage } from '../../lib/apiError'
import { imageKeys } from '../../queries/imageInventory'
import { useApiMutation } from '../../queries/useApiMutation'

export interface ImagePrepullBody {
  node: string
  ref: string
}

interface ImagePrepullResult {
  node: string
  ref: string
  pulled: boolean
}

export function useImagePrepull() {
  return useApiMutation<ImagePrepullResult, ImagePrepullBody>({
    meta: { errorToast: false },
    invalidate: [imageKeys.all],
    fn: async (body) => {
      const res = await fetch('/api/v1/images/prepull', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `pre-pull failed: ${res.status}`),
        )
      }
      return (await res.json()) as ImagePrepullResult
    },
  })
}

// ref: 893d92c31951
