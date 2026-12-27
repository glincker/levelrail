import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

export interface IntegrityImage {
  app: string
  node_id?: string
  image: string
  deploy_id?: string
  present: boolean
  first_missing_at?: string
  checked_at?: string
}

export interface ImageIntegrityReport {
  missing: number
  images: IntegrityImage[] | null
  unchecked: number
  repaired: number
}

const PATH = '/api/v1/system/images/integrity'
const NOT_CONFIGURED = 501

export const imageIntegrityKeys = {
  report: () => ['image-integrity'] as const,
}

async function call(init?: RequestInit): Promise<ImageIntegrityReport> {
  const res = await fetch(PATH, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as ImageIntegrityReport
}

/** Resolves to null when the image guard is off on this server. */
export function useImageIntegrity(enabled: boolean) {
  return useQuery({
    queryKey: imageIntegrityKeys.report(),
    enabled,
    retry: false,
    queryFn: async ({ signal }) => {
      try {
        return await call({ signal })
      } catch (err) {
        if (err instanceof ApiError && err.status === NOT_CONFIGURED) {
          return null
        }
        throw err
      }
    },
  })
}

export function useCheckImageIntegrity() {
  return useApiMutation<ImageIntegrityReport>({
    meta: { errorToast: false },
    invalidate: [imageIntegrityKeys.report()],
    fn: () => call({ method: 'POST' }),
  })
}

// ref: 1bb9924e675c
