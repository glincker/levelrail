import { apiRequest } from '../../lib/apiRequest'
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
      return apiRequest<ImagePrepullResult>('/api/v1/images/prepull', {
        method: 'POST',
        body,
        fallbackMessage: 'pre-pull failed',
      })
    },
  })
}

// ref: 893d92c31951
