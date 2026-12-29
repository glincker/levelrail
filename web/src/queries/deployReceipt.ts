import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { deployReceiptUrl } from '../components/deploy/deployReceiptUrl'
import { readSignal } from '../lib/apiRequest'

export interface DeployImageSize {
  state: 'compared' | 'first' | 'unknown'
  bytes?: number
  previous_bytes?: number
  delta_bytes?: number
  grew: boolean
  warn_percent: number
}

export function useDeployImageSize(appName: string, deployId: string) {
  return useQuery({
    queryKey: ['deploy-receipt-image-size', appName, deployId],
    queryFn: async ({ signal }): Promise<DeployImageSize | null> => {
      const res = await fetch(deployReceiptUrl(appName, deployId), {
        signal: readSignal(signal),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `image size failed: ${res.status}`),
        )
      }
      const body = (await res.json()) as { image_size?: DeployImageSize }
      return body.image_size ?? null
    },
  })
}

// ref: 4ba1705967c8
